import { useQuery } from "@tanstack/react-query";
import { Megaphone } from "lucide-react";
import { Link } from "react-router";
import { api } from "../../api/client";
import { Panel } from "../../components/Panel";
import { Pill } from "../../components/Pill";
import { count } from "../../lib/format";
import { scopePath } from "../../nav";
import { statusLabel, type CampaignRate } from "../campaigns/campaign-utils";

/** CampaignSummary is the part of one campaign in GET /api/agents/{id}/campaigns that the overview shows. */
interface CampaignSummary {
  id: number;
  name: string;
  status: string;
  countries: string[];
  contacted: number;
  waiting: number;
  replies: CampaignRate;
  positive: CampaignRate;
}

/** CampaignsPanel is the overview's summary of the agent's campaigns over the last 30 days, linking each one. */
export function CampaignsPanel({ agentID }: { agentID: string }) {
  // The key and path are the Campaigns screen's for 30 days, so the two share one read.
  const { data, isError } = useQuery({
    queryKey: ["campaigns", agentID, 30],
    queryFn: () => api<{ campaigns: CampaignSummary[] }>(`/api/agents/${agentID}/campaigns?days=30`),
  });
  const campaigns = data?.campaigns ?? [];

  return (
    <Panel
      title="Campaigns"
      icon={Megaphone}
      meta={
        <>
          Last 30 days ·{" "}
          <Link to={scopePath(agentID, "campaigns")} className="text-accent hover:underline">
            All campaigns
          </Link>
        </>
      }
      className="px-0 pb-0 [&>header]:px-5"
    >
      {isError ? (
        <p role="alert" className="px-5 pb-5 text-negative">
          The campaigns could not be read. Try again.
        </p>
      ) : !data ? null : campaigns.length === 0 ? (
        <p className="px-5 pb-5 text-muted">No campaigns yet.</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left tabular-nums">
            <thead className="text-small text-muted">
              <tr className="border-b">
                <th className="px-5 py-2 font-medium">Campaign</th>
                <th className="px-3 py-2 font-medium">Status</th>
                <th className="px-3 py-2 text-right font-medium">Contacted</th>
                <th className="px-3 py-2 font-medium whitespace-nowrap">Replies / 100</th>
                <th className="hidden px-5 py-2 font-medium whitespace-nowrap sm:table-cell">Positive / 100</th>
              </tr>
            </thead>
            <tbody>
              {campaigns.map((c) => (
                <tr key={c.id} className="border-b border-rule last:border-0">
                  <td className="px-5 py-3">
                    <Link to={scopePath(agentID, `campaigns/${c.id}`)} className="font-medium hover:underline">
                      {c.name}
                    </Link>
                    {c.countries.length > 0 && <span className="block text-small text-muted">{c.countries.join(", ")}</span>}
                  </td>
                  <td className="px-3 py-3">
                    <Pill tone={c.status === "active" ? "positive" : "neutral"}>{statusLabel(c.status)}</Pill>
                  </td>
                  <td className="px-3 py-3 text-right">
                    {count(c.contacted)}
                    <span className="block text-small whitespace-nowrap text-muted">{count(c.waiting)} waiting</span>
                  </td>
                  <td className="px-3 py-3 whitespace-nowrap">{c.replies.words}</td>
                  <td className="hidden px-5 py-3 whitespace-nowrap sm:table-cell">{c.positive.words}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Panel>
  );
}
