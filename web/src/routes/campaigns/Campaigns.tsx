import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Coins, ThumbsUp, UserPlus, Users } from "lucide-react";
import { Link, useLocation } from "react-router";
import { api } from "../../api/client";
import { Kpis } from "../../components/Kpis";
import { PageHeader } from "../../components/PageHeader";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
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
      <PageHeader
        title="Campaigns"
        sub={<span className="tabular-nums">{value.campaigns.length} {value.campaigns.length === 1 ? "campaign" : "campaigns"} compared, last {days === 0 ? "all time" : `${days} days`}.</span>}
        actions={
          <>
            <Button asChild size="lg">
              <Link to={`/agents/${agent}/campaigns/new?channel=linkedin`}>New LinkedIn campaign</Link>
            </Button>
            <Button asChild size="lg" variant="primary">
              <Link to={`/agents/${agent}/campaigns/new`}>New campaign</Link>
            </Button>
          </>
        }
      />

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

      <Kpis
        label="Campaign totals"
        items={[
          { label: `Counted leads, ${days === 0 ? "all time" : `${days} days`}`, value: value.totals.counted, note: `${value.totals.waiting} still waiting`, icon: Users },
          { label: "Enrolled in window", value: value.totals.enrolled, note: `${value.totals.contacted} contacted`, icon: UserPlus },
          { label: "Positive replies", value: value.totals.positive, note: "counted leads", icon: ThumbsUp, tone: "positive" },
          { label: "Model cost", value: formatMoney(value.totals.cost_micros), note: "in this window", icon: Coins },
        ]}
      />

      <Panel title="Side-by-side comparison" meta="None is named the winner">
        {value.campaigns.length === 0 ? (
          <div className="rounded-control border border-dashed border-control p-3 text-muted">
            No campaigns yet. Start one to tell the agent where to hunt and what to say.
          </div>
        ) : (
          <div className="relative -mx-5 overflow-x-auto">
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
                    <td className="px-4 py-3"><Pill tone={campaign.status === "active" ? "positive" : "neutral"}>{statusLabel(campaign.status)}</Pill></td>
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
        <div className="mt-4 flex flex-col gap-1 text-small">
          <span><b className="font-medium">What "counted" means:</b> a contacted lead is counted once its first message was sent at least {value.settle_days} days ago.</span>
          <span className="text-muted">Below {value.show_rate_from} counted leads, only counts and "too few to say" are shown.</span>
        </div>
      </Panel>
    </div>
  );
}

function RateCell({ rate, bar = false }: { rate: CampaignRate; bar?: boolean }) {
  return (
    <td className="px-4 py-3">
      {rate.words}
      {bar && rate.of >= 20 && <span className="mt-1 block h-1.5 w-20 overflow-hidden rounded-full bg-raised"><i className="block h-full bg-accent" style={{ width: `${Math.min(100, rate.count / Math.max(1, rate.of) * 100)}%` }} /></span>}
    </td>
  );
}
