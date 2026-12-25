import type { Step } from "../../components/SequenceStrip";

/** AgentOverviewData is GET /api/agents/{id}/overview. Money is in millionths of a dollar; hrefs are relative to the agent. */
export interface AgentOverviewData {
  updated_at: string;
  days: number;
  pending: number;
  urgent: number;
  suggestions: number;
  funnel: { stage: string; label: string; count: number }[];
  channels: {
    channel: string;
    contacted: number;
    replied: number;
    positive: number;
    status: "ok" | "stopped" | "off";
    reason?: string;
    first_today: number;
    first_cap: number;
  }[];
  needs: { what: string; note: string; action: string; href: string }[];
  spend: { today_micros: number; budget_micros: number; period_micros: number };
  flights: { lead_id: number; name: string; steps: Step[] }[];
  strip_days: number;
}

/** minForPercent is the smallest count a share is given of; below it the counts alone are shown (PRD §7.4). */
const minForPercent = 20;

/** conversion is n as a share of the stage before, with its count, or the two counts alone when it is too small to say. */
export function conversion(n: number, prev: number, prevLabel: string): string {
  if (prev < minForPercent) return `${n} of ${prev}, too few to say`;
  return `${Math.round((n * 100) / prev)}% of ${prev} ${prevLabel.toLowerCase()}`;
}

/** barWidth is a stage's share of the leads found, as a percentage, at most 100. */
export const barWidth = (n: number, found: number) => (found > 0 ? Math.min(100, (n * 100) / found) : 0);

/** channelName is how the owner names a channel. */
export const channelName = (channel: string) =>
  channel === "email" ? "Email" : channel === "linkedin" ? "LinkedIn" : channel;

/** firstContacts is the email channel's first contacts today and the cap they count towards, or null without an email channel. */
export function firstContacts(channels: AgentOverviewData["channels"]): { today: number; cap: number } | null {
  const email = channels.find((c) => c.channel === "email");
  return email ? { today: email.first_today, cap: email.first_cap } : null;
}
