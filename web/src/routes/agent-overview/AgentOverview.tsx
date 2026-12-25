import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Inbox, Pause, Play, Plug, Reply, Send, ThumbsUp, TrendingUp, Wallet } from "lucide-react";
import { Link, useLocation, useSearchParams } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Kpis, type Kpi } from "../../components/Kpis";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { SequenceStrip } from "../../components/SequenceStrip";
import { Button } from "../../components/ui/button";
import { count, money } from "../../lib/format";
import { agentOf, scopePath } from "../../nav";
import type { Agent } from "../agents/agent";
import { NeedRow } from "../needs/NeedRow";
import { clock, dollars } from "../overview/figures";
import { CampaignsPanel } from "./CampaignsPanel";
import { barWidth, channelName, conversion, firstContacts, type AgentOverviewData } from "./funnel";

const statusPills = {
  ok: <Pill tone="positive">Working</Pill>,
  stopped: <Pill tone="negative">Stopped</Pill>,
  off: <Pill>Off</Pill>,
};

/** AgentOverview is one agent's own Overview: its pipeline, channels, campaigns, spend, what waits on the owner and sequences in flight. */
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
  const [, , contacted, replied, positive] = data.funnel;
  const first = firstContacts(data.channels);
  const kpis: Kpi[] = [
    first
      ? {
          label: "First contacts today",
          value: count(first.today),
          of: count(first.cap),
          icon: Send,
          meter: { value: first.today, max: first.cap },
          note: "Email, against today's cap",
        }
      : { label: "First contacts today", value: "–", icon: Send, note: "No email channel yet" },
    {
      label: `Replies, ${data.days} days`,
      value: count(replied.count),
      icon: Reply,
      note: conversion(replied.count, contacted.count, contacted.label),
    },
    {
      label: `Positive, ${data.days} days`,
      value: count(positive.count),
      icon: ThumbsUp,
      tone: "positive",
      note: conversion(positive.count, replied.count, replied.label),
    },
    {
      label: "Model spend today",
      value: money(dollars(data.spend.today_micros)),
      of: money(dollars(data.spend.budget_micros)),
      icon: Wallet,
      meter: { value: data.spend.today_micros, max: data.spend.budget_micros, muted: true },
      note: `${money(dollars(data.spend.period_micros))} in ${data.days} days`,
    },
  ];

  return (
    <>
      {agentsError && <p role="alert" className="mb-4 text-negative">This agent's sending status could not be read. Try again.</p>}
      {sending.isError && <p role="alert" className="mb-4 text-negative">That did not work. The service's log says why.</p>}
      <PageHeader
        title="Overview"
        pills={state && (state === "running" ? <Pill tone="positive">Running</Pill> : <Pill>Paused</Pill>)}
        sub={
          data.pending > 0 ? (
            <>
              <b>{count(data.pending)} waiting on you.</b>
              {data.urgent > 0 && ` ${count(data.urgent)} urgent.`}
            </>
          ) : (
            <b>Nothing is waiting on you.</b>
          )
        }
        actions={
          <>
            {state === "running" && (
              <Button disabled={sending.isPending} onClick={() => sending.mutate("pause")}>
                <Pause />
                Pause sending
              </Button>
            )}
            {state === "paused" && (
              <Button disabled={sending.isPending} onClick={() => sending.mutate("resume")}>
                <Play />
                Resume
              </Button>
            )}
            {data.pending > 0 && (
              <Button asChild variant="primary">
                <Link to={at("approvals")}>Review drafts</Link>
              </Button>
            )}
          </>
        }
      />
      <div className="-mt-2 mb-5 flex items-center gap-3">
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

      {state === "paused" && (
        <p role="status" className="mb-4 rounded-card border bg-surface px-4 py-3">
          Paused: nothing new is drafted or sent; replies and opt-outs are still read
        </p>
      )}
      <div className="grid gap-4">
        <Kpis label="Summary" items={kpis} />
        <div className="grid gap-4 xl:grid-cols-[minmax(0,1fr)_360px]">
          <div className="grid min-w-0 content-start gap-4">
            <Panel title="Needs you" icon={Inbox} meta={data.needs.length === 1 ? "1 item" : `${data.needs.length} items`}>
              {data.needs.length === 0 ? (
                <Empty>Nothing needs you right now.</Empty>
              ) : (
                <ul>
                  {data.needs.map((n) => (
                    <NeedRow key={n.what} need={{ ...n, count: 0, where: n.note, href: at(n.href) }} compact />
                  ))}
                </ul>
              )}
            </Panel>
            <CampaignsPanel agentID={id} />
            <ChannelsPanel data={data} />
          </div>

          <aside className="grid min-w-0 content-start gap-4">
            <Panel title="Pipeline" icon={TrendingUp} meta={`Last ${data.days} days`}>
              <div className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3.5 gap-y-2.5 tabular-nums">
                {data.funnel.map((s, i) => (
                  <div key={s.stage} className="contents">
                    <span className="grid">
                      {s.label}
                      {i > 0 && (
                        <span className="text-small text-muted">
                          {conversion(s.count, data.funnel[i - 1].count, data.funnel[i - 1].label)}
                        </span>
                      )}
                    </span>
                    <span className="h-2 overflow-hidden rounded-full bg-active">
                      <span
                        className="block h-full rounded-full bg-chart-1"
                        style={{ width: `${barWidth(s.count, data.funnel[0].count)}%` }}
                      />
                    </span>
                    <span className="text-right">{count(s.count)}</span>
                  </div>
                ))}
              </div>
              <p className="mt-3 text-small text-muted">Leads that reached each stage.</p>
            </Panel>
            {data.flights.length > 0 && (
              <Panel title="Sequences in flight" icon={Send} meta={`${data.strip_days} days each`}>
                <ul className="grid gap-3.5">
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
      </div>
    </>
  );
}

function ChannelsPanel({ data }: { data: AgentOverviewData }) {
  return (
    <Panel title="Channels" icon={Plug} meta={`Last ${data.days} days`} className="px-0 pb-0 [&>header]:px-5">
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
  );
}
