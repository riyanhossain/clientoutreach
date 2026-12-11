import { useQuery } from "@tanstack/react-query";
import { useLocation } from "react-router";
import { api } from "../../api/client";
import { Empty } from "../../components/Empty";
import { Kpis } from "../../components/Kpis";
import { Panel } from "../../components/Panel";
import { money } from "../../lib/format";
import { agentOf } from "../../nav";
import { spendBars } from "./cost-chart";
import { costLabel, costUnknownNote } from "./cost-label";

interface CostCount {
  count: number;
  cost_micros: number;
}

interface SpendRow {
  name: string;
  detail?: string;
  task?: string;
  calls: number;
  cost_micros: number;
  cost_unknown_calls: number;
}

interface CostsData {
  today_micros: number;
  budget_micros: number;
  spent_30d_micros: number;
  left_today_micros: number;
  today_percent: number;
  calls: number;
  per_qualified: CostCount;
  per_positive: CostCount;
  peak?: { date: string; cost_micros: number };
  days: { date: string; cost_micros: number }[];
  tasks: SpendRow[];
  models: SpendRow[];
  cost_unknown_calls: number;
}

const taskLabels: Record<string, string> = {
  score: "Scoring leads",
  classify: "Classifying replies",
  extract: "Reading sites",
  draft: "Drafting sequences",
  reply: "Drafting replies",
  review: "Reviewing drafts",
  plan: "Planning strategies",
};

function moneyPer(costMicros: number, count: number): string {
  return count ? money(costMicros / count / 1_000_000) : "—";
}

function dateLabel(date: string): string {
  return new Intl.DateTimeFormat("en", { month: "short", day: "numeric" }).format(new Date(`${date}T00:00:00`));
}

function SpendChart({ days }: { days: CostsData["days"] }) {
  const chart = spendBars(days);
  return (
    <div className="overflow-x-auto">
      <svg viewBox="0 0 1000 240" className="min-w-[640px]" role="img" aria-label="Model spend per day for 30 days">
        {[0, 1, 2, 3].map((tick) => {
          const y = 198 - tick * 60;
          return (
            <g key={tick}>
              <path d={`M54 ${y}H954`} stroke="var(--grid)" />
              <text x="46" y={y + 4} textAnchor="end" fill="var(--faint)" className="text-small">
                {money((chart.max * tick) / 3 / 1_000_000)}
              </text>
            </g>
          );
        })}
        {chart.bars.map((bar) => (
          <rect
            key={bar.date}
            x={bar.x - 8}
            y={198 - bar.height}
            width="16"
            height={bar.height}
            fill="var(--chart-1)"
          >
            <title>{`${dateLabel(bar.date)}: ${money(bar.cost_micros / 1_000_000)}`}</title>
          </rect>
        ))}
        {[0, Math.floor((days.length - 1) / 2), days.length - 1].map((index) => {
          const day = days[index];
          if (!day) return null;
          const x = chart.bars[index]?.x ?? 54;
          return (
            <text key={day.date} x={x} y="226" textAnchor="middle" fill="var(--muted)" className="text-small">
              {index === days.length - 1 ? "Today" : dateLabel(day.date)}
            </text>
          );
        })}
      </svg>
    </div>
  );
}

/** Costs shows one agent's model spend and the same 30-day breakdown as the old costs screen. */
export function Costs() {
  const id = agentOf(useLocation().pathname) ?? "";
  const { data, isPending, error } = useQuery({
    queryKey: ["agent", id, "costs"],
    queryFn: () => api<CostsData>(`/api/agents/${encodeURIComponent(id)}/costs`),
  });

  if (isPending) return <p role="status" className="text-muted">Loading costs…</p>;
  if (error || !data) return <p role="alert" className="text-negative">Costs could not be loaded.</p>;

  const qualified = data.per_qualified;
  const positive = data.per_positive;
  const peak = data.peak ? `${money(data.peak.cost_micros / 1_000_000)} on ${dateLabel(data.peak.date)}` : "No spend yet";
  const percent = data.budget_micros > 0 ? `${data.today_percent}% of the daily budget` : "No daily budget set";

  return (
    <div className="grid gap-5">
      <header>
        <h1 className="text-title font-semibold">Costs</h1>
        <p className="mt-1 text-muted">
          <strong className="font-medium text-ink">{money(data.today_micros / 1_000_000)} spent today</strong> of a{" "}
          {money(data.budget_micros / 1_000_000)} daily budget. Drafting stops for the day when the budget is reached.
        </p>
        {data.cost_unknown_calls > 0 && <p className="mt-1 text-warning">{costUnknownNote(data.cost_unknown_calls)}</p>}
      </header>
      <Kpis
        label="Model costs"
        items={[
          {
            label: "Today",
            value: money(data.today_micros / 1_000_000),
            of: money(data.budget_micros / 1_000_000),
            note: percent,
          },
          {
            label: "Last 30 days",
            value: money(data.spent_30d_micros / 1_000_000),
            note: `${data.calls.toLocaleString("en")} model calls`,
          },
          {
            label: "Per qualified lead",
            value: moneyPer(qualified.cost_micros, qualified.count),
            note: qualified.count
              ? `${money(qualified.cost_micros / 1_000_000)} spent, ${qualified.count} qualified`
              : "none qualified in 30 days",
          },
          {
            label: "Per positive reply",
            value: moneyPer(positive.cost_micros, positive.count),
            note: positive.count
              ? `${money(positive.cost_micros / 1_000_000)} spent, ${positive.count} positive`
              : "none positive in 30 days",
          },
        ]}
      />
      <Panel title="Spend per day" meta={`Highest day ${peak}`}>
        {data.days.some((day) => day.cost_micros > 0) ? (
          <SpendChart days={data.days} />
        ) : (
          <Empty>No model spend in the last 30 days.</Empty>
        )}
      </Panel>
      <div className="grid gap-4 frame:grid-cols-2">
        <Panel title="By job">
          {data.tasks.length ? (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-body">
                <thead className="text-small text-faint">
                  <tr><th className="pb-2 font-normal">Job</th><th className="pb-2 text-right font-normal">Calls</th><th className="pb-2 text-right font-normal">Cost</th></tr>
                </thead>
                <tbody>
                  {data.tasks.map((row) => (
                    <tr key={row.task} className="border-t border-rule">
                      <td className="py-2">{taskLabels[row.task ?? ""] ?? row.name}</td>
                      <td className="py-2 text-right tabular-nums">{row.calls.toLocaleString("en")}</td>
                      <td className="py-2 text-right tabular-nums">{costLabel(row.cost_micros, row.cost_unknown_calls)}</td>
                    </tr>
                  ))}
                  <tr className="border-t border-rule text-muted">
                    <td className="py-2">Total</td>
                    <td className="py-2 text-right tabular-nums">{data.calls.toLocaleString("en")}</td>
                    <td className="py-2 text-right font-semibold tabular-nums">{money(data.spent_30d_micros / 1_000_000)}</td>
                  </tr>
                </tbody>
              </table>
            </div>
          ) : <Empty>No model calls in the last 30 days.</Empty>}
        </Panel>
        <Panel title="By model">
          {data.models.length ? (
            <div className="overflow-x-auto">
              <table className="w-full text-left text-body">
                <thead className="text-small text-faint">
                  <tr><th className="pb-2 font-normal">Model</th><th className="pb-2 text-right font-normal">Cost</th></tr>
                </thead>
                <tbody>
                  {data.models.map((row) => (
                    <tr key={row.name} className="border-t border-rule">
                      <td className="py-2"><span className="font-mono">{row.name}</span><span className="block text-small text-muted">{row.detail}</span></td>
                      <td className="py-2 text-right tabular-nums">{costLabel(row.cost_micros, row.cost_unknown_calls)}</td>
                    </tr>
                  ))}
                  <tr className="border-t border-rule text-muted"><td className="py-2">Total</td><td className="py-2 text-right font-semibold tabular-nums">{money(data.spent_30d_micros / 1_000_000)}</td></tr>
                  <tr className="border-t border-rule text-muted"><td className="py-2">Daily budget</td><td className="py-2 text-right tabular-nums">{money(data.budget_micros / 1_000_000)}</td></tr>
                  <tr className="border-t border-rule text-muted"><td className="py-2">Left today</td><td className="py-2 text-right tabular-nums">{money(data.left_today_micros / 1_000_000)}</td></tr>
                </tbody>
              </table>
            </div>
          ) : <Empty>No models used in the last 30 days.</Empty>}
        </Panel>
      </div>
    </div>
  );
}
