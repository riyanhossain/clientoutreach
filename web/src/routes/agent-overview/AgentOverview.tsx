import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Link, useLocation, useSearchParams } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { SequenceStrip } from "../../components/SequenceStrip";
import { Button } from "../../components/ui/button";
import { count, money } from "../../lib/format";
import { agentOf, scopePath } from "../../nav";
import type { Agent } from "../agents/agent";
import { NeedRow } from "../needs/NeedRow";
import { clock, dollars } from "../overview/figures";
import { barWidth, channelName, conversion, type AgentOverviewData } from "./funnel";

const statusPills = {
  ok: <Pill tone="positive">Working</Pill>,
  stopped: <Pill tone="negative">Stopped</Pill>,
  off: <Pill>Off</Pill>,
};

/** AgentOverview is one agent's own Overview: its pipeline, channels, spend, what waits on the owner and sequences in flight. */
export function AgentOverview() {
  const id = agentOf(useLocation().pathname);
  const agentID = id ?? "";
  const client = useQueryClient();
  const [params, setParams] = useSearchParams();
  const days = params.get("days") === "7" ? 7 : 30;
  const { data, isError } = useQuery({
    queryKey: ["agent-overview", agentID, days],
    queryFn: () => api<AgentOverviewData>(`/api/agents/${agentID}/overview${days === 7 ? "?days=7" : ""}`),
    refetchInterval: 30_000,
    enabled: id !== null,
  });
  const { data: agents, isError: agentsError } = useQuery({
    queryKey: ["agents"],
    queryFn: async () => (await api<{ agents: Agent[] }>("/api/agents")).agents,
    enabled: id !== null,
  });
  const sending = useMutation({
    mutationFn: (action: "pause" | "resume") => api(`/api/agents/${agentID}/${action}`, { method: "POST" }),
    onSuccess: async () => {
      await Promise.all([
        client.invalidateQueries({ queryKey: ["agents"] }),
        client.invalidateQueries({ queryKey: ["agent-overview", agentID] }),
      ]);
    },
  });
  if (id === null) return <p className="text-negative">There is no agent at this address.</p>;
  if (isError) return <p role="alert" className="text-negative">This agent's overview could not be read. Try again.</p>;
  if (!data) return null;

  const at = (to: string) => scopePath(id, to);
  const state = agents?.find((agent) => agent.id === id)?.state;
  const replied = data.funnel[3];

  return (
    <>
      {agentsError && <p role="alert" className="mb-4 text-negative">This agent's sending status could not be read. Try again.</p>}
      {sending.isError && <p role="alert" className="mb-4 text-negative">That did not work. The service's log says why.</p>}
      <div className="mb-4 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-title font-semibold">Overview</h1>
          <p className="mt-1 text-muted">
            {data.pending > 0 ? (
              <>
                <b className="font-medium text-ink">{count(data.pending)} waiting on you.</b>
                {data.urgent > 0 && ` ${count(data.urgent)} urgent.`}
              </>
            ) : (
              <b className="font-medium text-ink">Nothing is waiting on you.</b>
            )}
          </p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          {state === "running" && (
            <Button disabled={sending.isPending} onClick={() => sending.mutate("pause")}>
              Pause sending
            </Button>
          )}
          {data.pending > 0 && (
            <Button asChild variant="primary">
              <Link to={at("approvals")}>Review drafts</Link>
            </Button>
          )}
        </div>
      </div>
      {state === "paused" && (
        <div role="status" className="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-card border px-4 py-3">
          <p>Paused: nothing new is drafted or sent; replies and opt-outs are still read</p>
          <Button disabled={sending.isPending} onClick={() => sending.mutate("resume")}>
            Resume
          </Button>
        </div>
      )}
      <div className="mb-6 flex items-center gap-3">
        <div role="group" aria-label="Period" className="inline-flex rounded-control border p-0.5">
          {[7, 30].map((d) => (
            <button
              key={d}
              type="button"
              aria-pressed={days === d}
              onClick={() => setParams(d === 30 ? {} : { days: String(d) })}
              className="h-7 rounded-[4px] px-3 text-muted aria-pressed:bg-active aria-pressed:text-ink"
            >
              {d} days
            </button>
          ))}
        </div>
        <span className="text-small text-faint tabular-nums">Updated {clock(data.updated_at)}</span>
      </div>

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_384px]">
        <div className="grid min-w-0 content-start gap-6">
          <Kpis
            label="Summary"
            items={[
              { label: "Waiting on you", value: count(data.pending), note: `${count(data.urgent)} urgent` },
              {
                label: `Replies, ${data.days} days`,
                value: count(replied.count),
                note: conversion(replied.count, data.funnel[2].count, data.funnel[2].label),
              },
              {
                label: "Model spend today",
                value: money(dollars(data.spend.today_micros)),
                of: money(dollars(data.spend.budget_micros)),
                note: `${money(dollars(data.spend.period_micros))} in ${data.days} days`,
              },
            ]}
          />
          <Panel title={`Pipeline, last ${data.days} days`} meta="Leads that reached each stage">
            <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-4 gap-y-2.5 tabular-nums sm:grid-cols-[auto_minmax(0,1fr)_auto_auto]">
              {data.funnel.map((s, i) => (
                <div key={s.stage} className="contents">
                  <span>{s.label}</span>
                  <span className="h-2 overflow-hidden rounded-full bg-raised">
                    <span
                      className="block h-full rounded-full bg-chart-1"
                      style={{ width: `${barWidth(s.count, data.funnel[0].count)}%` }}
                    />
                  </span>
                  <span className="text-right">{count(s.count)}</span>
                  <span className="hidden text-small text-muted sm:inline">
                    {i > 0 && conversion(s.count, data.funnel[i - 1].count, data.funnel[i - 1].label)}
                  </span>
                </div>
              ))}
            </div>
          </Panel>
          <Panel title="Channels" meta={`Last ${data.days} days`} className="px-0 pb-0 [&>header]:px-5">
            {data.channels.length === 0 ? (
              <p className="px-5 pb-5 text-muted">No channel is turned on yet.</p>
            ) : (
              <div className="overflow-x-auto">
                <table className="w-full text-left tabular-nums">
                  <thead className="text-small text-muted">
                    <tr className="border-b">
                      <th className="px-5 py-2 font-medium">Channel</th>
                      <th className="px-3 py-2 text-right font-medium">Contacted</th>
                      <th className="px-3 py-2 text-right font-medium">Replied</th>
                      <th className="px-3 py-2 text-right font-medium">Positive</th>
                      <th className="px-3 py-2 font-medium">Status</th>
                      <th className="px-5 py-2 text-right font-medium whitespace-nowrap">First contacts today</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.channels.map((c) => (
                      <tr key={c.channel} className="border-b border-rule last:border-0">
                        <td className="px-5 py-3 font-medium">{channelName(c.channel)}</td>
                        <td className="px-3 py-3 text-right">{count(c.contacted)}</td>
                        <td className="px-3 py-3 text-right">{count(c.replied)}</td>
                        <td className="px-3 py-3 text-right">{count(c.positive)}</td>
                        <td className="px-3 py-3">
                          {statusPills[c.status]}
                          {c.reason && <span className="ml-2 text-small text-muted">{c.reason}</span>}
                        </td>
                        <td className="px-5 py-3 text-right whitespace-nowrap">
                          {count(c.first_today)} <span className="text-muted">of {count(c.first_cap)}</span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </Panel>
        </div>

        <aside className="grid content-start gap-6">
          <section aria-labelledby="agent-needs-h">
            <h2 id="agent-needs-h" className="mb-2 text-section font-semibold">
              Needs you
            </h2>
            {data.needs.length === 0 ? (
              <Empty>Nothing needs you right now.</Empty>
            ) : (
              <div className="rounded-card border px-4">
                {data.needs.map((n) => (
                  <NeedRow key={n.what} need={{ ...n, count: 0, where: n.note, href: at(n.href) }} compact />
                ))}
              </div>
            )}
          </section>
          {data.flights.length > 0 && (
            <Panel title="Sequences in flight" meta={`${data.strip_days} days each`}>
              <ul className="grid gap-3">
                {data.flights.map((f) => (
                  <li key={f.lead_id} className="grid gap-1">
                    <Link to={at(`leads/${f.lead_id}`)} className="truncate font-medium hover:underline">
                      {f.name}
                    </Link>
                    <SequenceStrip days={data.strip_days} steps={f.steps} />
                  </li>
                ))}
              </ul>
            </Panel>
          )}
        </aside>
      </div>
    </>
  );
}
