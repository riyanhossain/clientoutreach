import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Button } from "../../components/ui/button";
import { agentOf } from "../../nav";
import { formatMoney, positiveNote, statusLabel, type CampaignRate } from "./campaign-utils";

interface CampaignRow {
  id: number;
  name: string;
  segment: string;
  source: string;
  channel: string;
  status: string;
  countries: string[];
  enrolled: number;
  contacted: number;
  waiting: number;
  counted: number;
  replies: CampaignRate;
  positive: CampaignRate;
  stops: CampaignRate;
  cost_micros: number;
  cost_per_positive?: number;
}

interface CampaignsResponse {
  days: number;
  campaigns: CampaignRow[];
  totals: {
    enrolled: number;
    contacted: number;
    counted: number;
    positive: number;
    waiting: number;
    cost_micros: number;
  };
  settle_days: number;
  show_rate_from: number;
}

export function Campaigns() {
  const agent = agentOf(useLocation().pathname) ?? "";
  const [days, setDays] = useState(90);
  const { data, isLoading } = useQuery({
    queryKey: ["campaigns", agent, days],
    queryFn: () => api<CampaignsResponse>(`/api/agents/${agent}/campaigns?days=${days}`),
    enabled: agent !== "",
  });

  if (isLoading) return <p className="text-muted">Loading campaigns...</p>;

  const value = data ?? { campaigns: [], totals: { enrolled: 0, contacted: 0, counted: 0, positive: 0, waiting: 0, cost_micros: 0 }, settle_days: 14, show_rate_from: 20 };

  return (
    <div className="space-y-4">
      <div className="flex items-end justify-between gap-4">
        <div>
          <h1 className="text-title font-medium">Campaigns</h1>
          <p className="mt-1 text-muted">
            {value.campaigns.length} {value.campaigns.length === 1 ? "campaign" : "campaigns"} compared, last {days === 0 ? "all time" : `${days} days`}.
          </p>
        </div>
        <div className="flex gap-2">
          <Button asChild>
            <Link to={`/agents/${agent}/campaigns/new?channel=linkedin`}>New LinkedIn campaign</Link>
          </Button>
          <Button asChild variant="primary">
            <Link to={`/agents/${agent}/campaigns/new`}>New campaign</Link>
          </Button>
        </div>
      </div>

      <div className="flex items-center justify-between">
        <div className="inline-flex rounded-control bg-raised p-0.5">
          {[30, 90, 0].map((option) => (
            <button
              key={option}
              type="button"
              aria-pressed={days === option}
              className="h-8 rounded-[4px] px-3 text-small text-muted aria-pressed:bg-surface aria-pressed:text-ink aria-pressed:shadow-none"
              onClick={() => setDays(option)}
            >
              {option === 0 ? "All" : `${option} days`}
            </button>
          ))}
        </div>
        <span className="text-small text-faint tabular-nums">Leads enrolled in the window</span>
      </div>

      <div className="grid grid-cols-2 gap-3 frame:grid-cols-4">
        <Kpi label={`Counted leads, ${days === 0 ? "all time" : `${days} days`}`} value={value.totals.counted} detail={`${value.totals.waiting} still waiting`} />
        <Kpi label="Enrolled in window" value={value.totals.enrolled} detail={`${value.totals.contacted} contacted`} />
        <Kpi label="Positive replies" value={value.totals.positive} detail="counted leads" />
        <Kpi label="Model cost" value={formatMoney(value.totals.cost_micros)} detail="in this window" />
      </div>

      <section className="overflow-hidden rounded-card border bg-surface">
        <div className="flex items-baseline justify-between px-5 pt-4">
          <h2 className="text-section font-medium">Side-by-side comparison</h2>
          <span className="text-small text-muted">None is named the winner</span>
        </div>
        {value.campaigns.length === 0 ? (
          <div className="m-5 rounded-control border border-dashed border-control p-3 text-muted">
            No campaigns yet. Start one to tell the agent where to hunt and what to say.
          </div>
        ) : (
          <div className="mt-3 overflow-x-auto">
            <table className="w-full border-collapse tabular-nums">
              <thead className="text-left text-small text-faint">
                <tr>
                  {["Campaign", "Channel", "Status", "Enrolled", "Contacted", "Counted", "Replies / 100", "Positive / 100", "Stop requests / 100", "Model cost", "Cost / positive"].map((label) => (
                    <th key={label} className="h-9 px-4 font-normal">{label}</th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {value.campaigns.map((campaign) => (
                  <tr key={campaign.id} className="border-t border-rule">
                    <td className="px-4 py-3 font-medium">
                      <Link className="hover:underline" to={`/agents/${agent}/campaigns/${campaign.id}`}>{campaign.name}</Link>
                      <span className="mt-0.5 block text-small font-normal text-muted">{campaign.countries.join(", ") || "No countries"}</span>
                    </td>
                    <td className="px-4 py-3">{campaign.channel === "email" ? "Email" : "LinkedIn"}</td>
                    <td className="px-4 py-3"><StatusPill status={campaign.status} /></td>
                    <td className="px-4 py-3 text-right">{campaign.enrolled}</td>
                    <td className="px-4 py-3 text-right">{campaign.contacted}<span className="block text-small text-muted">{campaign.waiting} waiting</span></td>
                    <td className="px-4 py-3 text-right">{campaign.counted}</td>
                    <RateCell rate={campaign.replies} />
                    <RateCell rate={campaign.positive} bar />
                    <RateCell rate={campaign.stops} />
                    <td className="px-4 py-3 text-right">{formatMoney(campaign.cost_micros)}</td>
                    <td className="px-4 py-3 text-right">
                      {campaign.cost_per_positive === undefined ? <span className="text-muted">–</span> : formatMoney(campaign.cost_per_positive)}
                      <span className="block text-small text-muted">{positiveNote(campaign.positive.count)}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
        <div className="m-5 flex flex-col gap-1 text-small">
          <span><b className="font-medium">What "counted" means:</b> a contacted lead is counted once its first message was sent at least {value.settle_days} days ago.</span>
          <span className="text-muted">Below {value.show_rate_from} counted leads, only counts and "too few to say" are shown.</span>
        </div>
      </section>
    </div>
  );
}

function Kpi({ label, value, detail }: { label: string; value: number | string; detail: string }) {
  return (
    <div className="rounded-card border p-4">
      <div className="text-small text-muted">{label}</div>
      <div className="mt-1 text-kpi font-medium tabular-nums">{value}</div>
      <div className="mt-1 text-small text-muted">{detail}</div>
    </div>
  );
}

function StatusPill({ status }: { status: string }) {
  const label = statusLabel(status);
  return <span className={status === "active" ? "rounded-[4px] bg-pill-positive px-2 py-1 text-small text-pill-positive-ink" : "rounded-[4px] bg-pill-neutral px-2 py-1 text-small text-pill-neutral-ink"}>{label}</span>;
}

function RateCell({ rate, bar = false }: { rate: CampaignRate; bar?: boolean }) {
  return (
    <td className="px-4 py-3">
      {rate.words}
      {bar && rate.of >= 20 && <span className="mt-1 block h-1.5 w-20 overflow-hidden rounded-full bg-raised"><i className="block h-full bg-accent" style={{ width: `${Math.min(100, rate.count / Math.max(1, rate.of) * 100)}%` }} /></span>}
    </td>
  );
}
