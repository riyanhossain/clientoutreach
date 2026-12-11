import { useQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { agentOf } from "../../nav";
import { waitingCount } from "./experiment-utils";

interface Rate {
  count: number;
  of: number;
  words: string;
}

interface Arm {
  name: string;
  brief: string;
  tag?: string;
  enrolled: number;
  contacted: number;
  counted: number;
  waiting: number;
  positive: Rate;
  replied: Rate;
  stops: Rate;
}

interface Experiment {
  campaign_id: number;
  campaign_name: string;
  channel: string;
  campaign_paused: boolean;
  started_at: string;
  ended_at?: string;
  active_scope: string;
  end_reason?: string;
  has_suggestion: boolean;
  verdict: string;
  verdict_words: string;
  days_to_go: number;
  days_words?: string;
  arms: Arm[];
}

interface ExperimentsResponse {
  updated_at: string;
  running: Experiment[];
  ended: Experiment[];
  min_counted: number;
  min_positive: number;
  settle_days: number;
  show_rate_from: number;
}

export function Experiments() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const { data, isLoading, isError } = useQuery({
    queryKey: ["experiments", agent],
    queryFn: () => api<ExperimentsResponse>(`/api/agents/${agent}/experiments`),
    enabled: agent !== "",
  });

  if (isLoading) return <p className="text-muted">Loading experiments...</p>;
  if (isError || !data) return <p role="alert" className="text-negative">Experiments could not be loaded.</p>;

  return (
    <div className="space-y-4">
      <header className="flex flex-wrap items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">Experiments</h1>
          <p className="mt-1 text-muted">
            <b className="font-medium tabular-nums">{countLabel(data.running.length, "running experiment")} and {data.ended.length} ended.</b>{" "}
            New leads are split between active angles and compared after each has {data.min_counted} counted contacts and
            together they have {data.min_positive} positive replies.
          </p>
        </div>
        <Link className="rounded-control border px-3 py-2 text-small hover:bg-raised" to={`/agents/${agent}/campaigns`}>
          Open campaigns
        </Link>
      </header>

      <div className="flex flex-wrap items-center justify-between gap-2 text-small text-muted">
        <span>An experiment never changes who is contacted, how fast, or whether drafts wait for you.</span>
        <span>Checked every hour · Updated {timeLabel(data.updated_at)}</span>
      </div>

      <section aria-labelledby="running-title" className="space-y-3">
        <div>
          <h2 id="running-title" className="text-section font-semibold">Running <span className="tabular-nums">({data.running.length})</span></h2>
          <p className="text-small text-muted">
            Each angle uses leads contacted at least {data.settle_days} days ago, with its 95% likely range per 100.
          </p>
        </div>
        {data.running.length === 0 ? (
          <Empty>{data.ended.length === 0 ? "No experiments yet. Give a campaign a second angle to start one." : "No experiments are running right now. Give a campaign a second angle to start one."}</Empty>
        ) : data.running.map((item) => <ExperimentCard key={`${item.campaign_id}-${item.started_at}`} item={item} agent={agent} showDates showRateFrom={data.show_rate_from} />)}
      </section>

      {data.ended.length > 0 && (
        <section aria-labelledby="ended-title" className="space-y-3">
          <div>
            <h2 id="ended-title" className="text-section font-semibold">Ended experiments <span className="tabular-nums">({data.ended.length})</span></h2>
            <p className="text-small text-muted">Adding, removing or switching off an angle ends an experiment. Pausing a campaign does not.</p>
          </div>
          {data.ended.map((item) => <ExperimentCard key={`${item.campaign_id}-${item.started_at}`} item={item} agent={agent} showDates showRateFrom={data.show_rate_from} />)}
        </section>
      )}
    </div>
  );
}

function ExperimentCard({ item, agent, showDates, showRateFrom }: { item: Experiment; agent: string; showDates: boolean; showRateFrom: number }) {
  return (
    <Panel className="space-y-3 p-0">
      <header className="flex flex-wrap items-center justify-between gap-2 px-5 pt-4">
        <div className="flex flex-wrap items-center gap-2">
          <h3 className="text-section font-medium">
            <Link className="hover:underline" to={`/agents/${agent}/campaigns/${item.campaign_id}`}>{item.campaign_name}</Link>
          </h3>
          <Pill>{item.channel}</Pill>
          {item.campaign_paused && <Pill>Campaign paused</Pill>}
          {item.end_reason && <Pill>{item.end_reason}</Pill>}
          <Verdict state={item.verdict} />
        </div>
        <span className="text-small text-muted">
          {showDates && (item.ended_at
            ? `${dateLabel(item.started_at)} to ${dateLabel(item.ended_at)}`
            : `Running since ${dateLabel(item.started_at)} · ${item.active_scope}`)}
        </span>
      </header>

      <div className="mx-5 rounded-control bg-raised p-3 text-small text-muted">
        <p>{item.verdict_words}</p>
        {item.days_words && <p className="mt-1"><b className="font-medium text-ink">Time to go:</b> {item.days_words}</p>}
        {item.has_suggestion && (
          <Link className="mt-2 inline-block underline" to={`/agents/${agent}/suggestions`}>See suggestion</Link>
        )}
      </div>

      <div className="overflow-x-auto">
        <table className="w-full min-w-[720px] border-collapse text-small tabular-nums">
          <thead className="text-left text-faint">
            <tr>
              {["Angle", "Enrolled", "Counted", "Positive replies / 100", "All replies / 100", "Stop requests / 100"].map((label) => (
                <th key={label} className="border-b border-rule px-4 py-2 font-normal">{label}</th>
              ))}
            </tr>
          </thead>
          <tbody>
            {item.arms.map((arm) => (
              <tr key={arm.name} className="border-b border-rule last:border-0">
                <td className="max-w-64 px-4 py-3 align-top">
                  <span className="font-medium">{arm.name}</span>
                  {arm.tag && <span className="ml-2"><Pill tone={arm.tag === "Ahead" ? "positive" : "neutral"}>{arm.tag}</Pill></span>}
                  <span className="mt-1 block whitespace-normal text-muted">{arm.brief}</span>
                  <span className="mt-1 block text-muted md:hidden">{arm.counted} counted · {arm.positive.words} positive · {arm.stops.words} stops</span>
                </td>
                <td className="px-4 py-3 text-right align-top">{arm.enrolled}</td>
                <td className="px-4 py-3 text-right align-top">{arm.counted}<span className="block text-muted">{waitingCount(arm.contacted, arm.counted)} waiting</span></td>
                <td className="px-4 py-3 align-top">{arm.positive.words}</td>
                <td className="px-4 py-3 align-top">{arm.replied.words}</td>
                <td className="px-4 py-3 align-top">{arm.stops.words}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <div className="px-5 pb-4 text-small text-muted">
        Below {showRateFrom} counted contacts, rates are shown as counts and “too few to say”.
      </div>
    </Panel>
  );
}

function Verdict({ state }: { state: string }) {
  switch (state) {
    case "clear": return <Pill tone="positive">Clear difference</Pill>;
    case "mixed": return <Pill tone="warning">Mixed</Pill>;
    case "no_clear_difference": return <Pill>No clear difference</Pill>;
    default: return <Pill>Too early</Pill>;
  }
}

function dateLabel(value: string): string {
  const date = new Date(value);
  return new Intl.DateTimeFormat(undefined, { weekday: "short", day: "numeric", month: "short" }).format(date);
}

function timeLabel(value: string): string {
  return new Intl.DateTimeFormat(undefined, { hour: "2-digit", minute: "2-digit" }).format(new Date(value));
}

function countLabel(value: number, singular: string): string {
  return `${value} ${singular}${value === 1 ? "" : "s"}`;
}
