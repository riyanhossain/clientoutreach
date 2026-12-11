import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { agentOf } from "../../nav";
import { AlertEmail } from "./AlertEmail";

interface SystemData {
  running_since: string;
  oldest_queued: string;
  counts: { label: string; value: number; note: string }[];
  schedules: { job: string; every: string; last_ran: string; next: string }[];
  failures: { when: string; job: string; error: string }[];
  days: { label: string; today: boolean; spans: { x: string; width: string }[] }[];
  gaps: { period: string; length: string }[];
}

/** System shows this agent's queue, schedules, recent failures and uptime. */
export function System() {
  const id = agentOf(useLocation().pathname) ?? "";
  const { data, isPending, error } = useQuery({
    queryKey: ["agent", id, "system"],
    queryFn: () => api<SystemData>(`/api/agents/${encodeURIComponent(id)}/system`),
  });

  if (isPending) return <p role="status" className="text-muted">Loading system status…</p>;
  if (error || !data) return <p role="alert" className="text-negative">System status could not be loaded.</p>;

  return (
    <div className="grid gap-5">
      <header>
        <h1 className="text-title font-semibold">System</h1>
        <p className="mt-1 text-muted">
          <strong className="font-medium text-ink">
            {data.running_since ? `Running since ${data.running_since}.` : "No running time recorded yet."}
          </strong>{" "}
          {data.oldest_queued
            ? `A job has been waiting ${data.oldest_queued} to run.`
            : "Every job that was due has run."}
        </p>
      </header>
      <Kpis
        label="Job status"
        items={data.counts.map((count) => ({
          label: count.label,
          value: count.value.toLocaleString("en"),
          note: count.note || undefined,
        }))}
      />
      <div className="grid items-start gap-4 frame:grid-cols-[minmax(0,1fr)_384px]">
        <div className="grid gap-4">
          <Panel title="What runs, and when">
            {data.schedules.length ? (
              <div className="overflow-x-auto">
                <table className="w-full text-left text-body frame:min-w-[560px]">
                  <thead className="text-small text-faint">
                    <tr>
                      <th className="pb-2 font-normal">Job</th>
                      <th className="pb-2 font-normal max-frame:hidden">How often</th>
                      <th className="pb-2 text-right font-normal max-frame:hidden">Last ran</th>
                      <th className="pb-2 text-right font-normal max-frame:hidden">Runs next</th>
                    </tr>
                  </thead>
                  <tbody>
                    {data.schedules.map((schedule) => (
                      <tr key={schedule.job} className="border-t border-rule">
                        <td className="py-2 font-medium">
                          {schedule.job}
                          <span className="block text-small text-muted frame:hidden">{schedule.every}</span>
                          <span className="block text-small text-muted frame:hidden">Last ran {schedule.last_ran} · Runs next {schedule.next}</span>
                        </td>
                        <td className="py-2 text-muted max-frame:hidden">{schedule.every}</td>
                        <td className="py-2 text-right tabular-nums max-frame:hidden">{schedule.last_ran}</td>
                        <td className="py-2 text-right tabular-nums max-frame:hidden">{schedule.next}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : <Empty>Nothing is scheduled yet.</Empty>}
          </Panel>
          <Panel title="Recent failures" meta="the last 20">
            {data.failures.length ? (
              <>
                <div className="grid gap-3 frame:hidden">
                  {data.failures.map((failure, index) => (
                    <div key={`${failure.when}-${failure.job}-${index}`} className="border-t border-rule pt-3">
                      <p className="text-small tabular-nums text-muted">{failure.when}</p>
                      <p className="mt-1 font-medium">{failure.job}</p>
                      <p className="mt-1 whitespace-normal text-muted">{failure.error}</p>
                    </div>
                  ))}
                </div>
                <div className="hidden overflow-x-auto frame:block">
                  <table className="w-full min-w-[520px] text-left text-body">
                  <thead className="text-small text-faint">
                    <tr><th className="pb-2 font-normal">When</th><th className="pb-2 font-normal">Job</th><th className="pb-2 font-normal">What went wrong</th></tr>
                  </thead>
                  <tbody>
                    {data.failures.map((failure, index) => (
                      <tr key={`${failure.when}-${failure.job}-${index}`} className="border-t border-rule">
                        <td className="py-2 text-muted tabular-nums">{failure.when}</td>
                        <td className="py-2 font-medium">{failure.job}</td>
                        <td className="py-2 whitespace-normal text-muted">{failure.error}</td>
                      </tr>
                    ))}
                  </tbody>
                  </table>
                </div>
              </>
            ) : <Empty>No job has failed.</Empty>}
          </Panel>
        </div>
        <div className="grid gap-4">
          <Panel title="When this agent was running" meta="14 days">
            <div className="grid gap-1">
              {data.days.map((day) => (
                <div key={day.label} className="flex items-center gap-3 text-small">
                  <span className={`w-12 shrink-0 tabular-nums ${day.today ? "text-ink" : "text-muted"}`}>{day.label}</span>
                  <svg viewBox="0 0 250 8" className="h-2 w-full" aria-hidden="true">
                    <rect width="250" height="8" rx="2" fill="var(--raised)" />
                    {day.spans.map((span, index) => (
                      <rect key={index} x={span.x} width={span.width} height="8" rx="2" fill="var(--chart-1)" />
                    ))}
                  </svg>
                </div>
              ))}
            </div>
            <div className="ml-12 mt-1 flex justify-between text-small text-muted">
              <span>00:00</span><span>12:00</span><span>24:00</span>
            </div>
            {data.gaps.length > 0 && (
              <div className="mt-4 border-t border-rule pt-2">
                {data.gaps.map((gap) => (
                  <div key={`${gap.period}-${gap.length}`} className="flex min-w-0 items-center gap-2 border-t border-rule py-2 first:border-0">
                    <span className="shrink-0">Not running</span>
                    <span className="min-w-0 truncate text-small text-muted">{gap.period}</span>
                    <span className="ml-auto shrink-0 text-small tabular-nums">{gap.length}</span>
                  </div>
                ))}
              </div>
            )}
          </Panel>
          <AlertEmail id={id} />
        </div>
      </div>
    </div>
  );
}
