import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Pause, Play, Plus } from "lucide-react";
import { Link, Navigate } from "react-router";
import { api } from "../../api/client";
import { BarsChart } from "../../components/BarsChart";
import { Empty } from "../../components/Empty";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { Button } from "../../components/ui/button";
import { count, money } from "../../lib/format";
import { scopePath } from "../../nav";
import { goalLabel } from "../agents/agent";
import { NeedRow } from "../needs/NeedRow";
import { clock, dayLabels, dollars, finding, memory, processor, stateLabel, type AgentRow, type OverviewData } from "./figures";

/** Overview is every agent together (design/web/fleet.html): today's figures, the agents, and what waits on the owner. */
export function Overview() {
  const client = useQueryClient();
  const { data, isError } = useQuery({
    queryKey: ["overview"],
    queryFn: () => api<OverviewData>("/api/overview"),
    refetchInterval: 30_000,
  });
  const all = useMutation({
    mutationFn: (path: string) => api(path, { method: "POST" }),
    onSuccess: () => client.invalidateQueries(),
  });
  if (isError) return <p role="alert" className="text-negative">The overview could not be read. Try again.</p>;
  if (!data) return null;
  if (data.agents.length === 0) return <Navigate to="/welcome/1" replace />;

  const t = data.totals;
  const anyPaused = data.agents.some((a) => a.state === "paused");
  const anySending = data.agents.some((a) => a.state === "running" || a.state === "planning");
  const waiting = data.agents.filter((a) => a.needs_you > 0).length;

  return (
    <>
      <div className="mb-6 flex flex-wrap items-start justify-between gap-3">
        <div>
          <h1 className="text-title font-semibold">Overview</h1>
          <p className="mt-1 text-muted">{finding(data.needs_total, data.agents)}</p>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <span className="hidden text-small text-faint tabular-nums sm:inline">Updated {clock(data.updated_at)}</span>
          {anySending && (
            <Button disabled={all.isPending} onClick={() => all.mutate("/api/pause-all")}>
              <Pause />
              Pause all sending
            </Button>
          )}
          {anyPaused && (
            <Button disabled={all.isPending} onClick={() => all.mutate("/api/resume-all")}>
              <Play />
              Resume all
            </Button>
          )}
          {data.needs_total > 0 && (
            <Button asChild variant="primary">
              <Link to="/needs">Review {count(data.needs_total)} items</Link>
            </Button>
          )}
        </div>
      </div>
      {all.isError && <p role="alert" className="mb-4 text-negative">That did not work for every agent. The service's log says why.</p>}

      <div className="grid gap-6 xl:grid-cols-[minmax(0,1fr)_340px]">
        <div className="grid min-w-0 content-start gap-6">
          <Kpis
            label="Today"
            items={[
              {
                label: "Waiting on you",
                value: count(t.needs_you),
                note: waiting === 1 ? "across 1 agent" : `across ${waiting} agents`,
              },
              {
                label: "Emails sent today",
                value: count(t.emails_sent),
                of: count(t.email_cap),
                note: `${count(Math.max(0, t.email_cap - t.emails_sent))} left under today's caps`,
              },
              { label: "Replies today", value: count(t.replies), note: `${count(t.positive)} positive` },
              {
                label: "Model spend today",
                value: money(dollars(t.spend_micros)),
                of: money(dollars(t.budget_micros)),
                note: "all daily budgets together",
              },
            ]}
          />
          <AgentsPanel agents={data.agents} />
          <Panel title="Emails sent per day" meta="All agents · last 14 days">
            <BarsChart
              labels={dayLabels(data.sent_per_day.map((d) => d.day))}
              values={data.sent_per_day.map((d) => d.emails)}
              highlight={data.sent_per_day.length - 1}
              reference={t.email_cap > 0 ? { value: t.email_cap, label: `Today's caps, ${count(t.email_cap)}` } : undefined}
              height={180}
            />
          </Panel>
        </div>

        <aside className="grid content-start gap-6">
          <section aria-labelledby="needs-h">
            <h2 id="needs-h" className="mb-2 text-section font-semibold">
              Needs you <span className="text-small font-normal text-faint">Most urgent first</span>
            </h2>
            {data.needs.length === 0 ? (
              <Empty>Nothing needs you right now.</Empty>
            ) : (
              <>
                <div className="rounded-card border px-4">
                  {data.needs.map((n, i) => (
                    <NeedRow key={i} need={n} compact />
                  ))}
                </div>
                <Button asChild className="mt-2 w-full">
                  <Link to="/needs">View all {count(data.needs_total)}</Link>
                </Button>
              </>
            )}
          </section>
          <Panel title="This server" meta="Last 5 minutes">
            {data.service ? (
              <dl className="grid grid-cols-[1fr_auto] gap-x-3 gap-y-2 tabular-nums">
                <dt>Memory</dt>
                <dd className="text-right">{memory(data.service.mem_bytes)}</dd>
                <dt>Processor</dt>
                <dd className="text-right">{processor(data.service.cpu_milli)}</dd>
              </dl>
            ) : (
              <p className="text-muted">Not measured in the last 5 minutes.</p>
            )}
          </Panel>
        </aside>
      </div>
    </>
  );
}

function AgentsPanel({ agents }: { agents: AgentRow[] }) {
  return (
    <Panel
      title="Agents"
      meta={agents.length === 1 ? "1 agent" : `${agents.length} agents`}
      className="px-0 pb-0 [&>header]:px-5"
    >
      <div className="overflow-x-auto">
        <table className="w-full text-left tabular-nums">
          <thead className="text-small text-muted">
            <tr className="border-b">
              <th className="px-5 py-2 font-medium">Agent</th>
              <th className="px-3 py-2 text-right font-medium">Emails today</th>
              <th className="px-3 py-2 text-right font-medium whitespace-nowrap">Leads ready</th>
              <th className="px-3 py-2 text-right font-medium whitespace-nowrap">Spend today</th>
              <th className="px-5 py-2 text-right font-medium whitespace-nowrap">Needs you</th>
            </tr>
          </thead>
          <tbody>
            {agents.map((a) => (
              <tr key={a.id} className="border-b border-rule">
                <td className="w-2/5 min-w-48 px-5 py-3">
                  <Link to={scopePath(a.id, "")} className="font-medium hover:underline">
                    {a.name}
                  </Link>
                  <div className="flex items-center gap-1.5 text-small text-muted">
                    <span
                      aria-hidden="true"
                      className={`size-1.5 flex-none rounded-full ${a.state === "running" ? "bg-positive" : a.state === "stopped" ? "bg-negative" : "bg-chart-grey"}`}
                    />
                    {stateLabel(a.state)} · {goalLabel(a.goal)}
                  </div>
                </td>
                <td className="px-3 py-3 text-right">
                  {a.email_cap > 0 ? (
                    <div className="ml-auto grid w-32 gap-1.5">
                      <span>
                        {count(a.emails_sent)} <span className="text-muted">of {count(a.email_cap)}</span>
                      </span>
                      <div
                        role="meter"
                        aria-label={`${a.name}, emails today`}
                        aria-valuemin={0}
                        aria-valuemax={a.email_cap}
                        aria-valuenow={a.emails_sent}
                        className="h-1.5 overflow-hidden rounded-full bg-raised"
                      >
                        <div
                          className="h-full rounded-full bg-chart-1"
                          style={{ width: `${Math.min(100, (a.emails_sent / a.email_cap) * 100)}%` }}
                        />
                      </div>
                    </div>
                  ) : (
                    <span className="whitespace-nowrap text-muted">Not sending yet</span>
                  )}
                </td>
                <td className="px-3 py-3 text-right">{count(a.leads_ready)}</td>
                <td className="px-3 py-3 text-right whitespace-nowrap">
                  {money(dollars(a.spend_micros))} <span className="text-muted">of {money(dollars(a.budget_micros))}</span>
                </td>
                <td className="px-5 py-3 text-right">
                  <Link to="/needs" className="hover:underline">
                    {count(a.needs_you)}
                  </Link>
                </td>
              </tr>
            ))}
            <tr>
              <td colSpan={4} className="px-5 py-3 text-muted">
                There is no limit on how many agents run.
              </td>
              <td className="px-5 py-3 text-right">
                <Button asChild size="sm">
                  <Link to="/new-agent">
                    <Plus />
                    Add an agent
                  </Link>
                </Button>
              </td>
            </tr>
          </tbody>
        </table>
      </div>
    </Panel>
  );
}
