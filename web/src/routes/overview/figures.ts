/** A needs-you item across agents (GET /api/needs, and the first few on GET /api/overview). */
export interface Need {
  what: string;
  count: number;
  agent_id?: string;
  where: string;
  note: string;
  action: string;
  href: string;
  stopped?: boolean;
}

export interface AgentRow {
  id: string;
  name: string;
  goal: string;
  state: "running" | "planning" | "paused" | "stopped";
  emails_sent: number;
  email_cap: number;
  leads_ready: number;
  replies: number;
  positive: number;
  spend_micros: number;
  budget_micros: number;
  needs_you: number;
}

/** OverviewData is GET /api/overview. Money is in millionths of a dollar. */
export interface OverviewData {
  updated_at: string;
  totals: {
    needs_you: number;
    emails_sent: number;
    email_cap: number;
    replies: number;
    positive: number;
    spend_micros: number;
    budget_micros: number;
  };
  agents: AgentRow[];
  sent_per_day: { day: string; emails: number }[];
  needs?: Need[] | null;
  needs_total: number;
  service: { at: string; mem_bytes: number; cpu_milli: number } | null;
}

/** dollars turns millionths of a dollar into dollars. */
export const dollars = (micros: number) => micros / 1_000_000;

const dayAndMonth = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short", timeZone: "UTC" });

/**
 * dayLabels names a run of days for a chart's axis: the first day and the
 * first of each month with their month, the others by number, the last as
 * "Today".
 */
export function dayLabels(days: string[]): string[] {
  return days.map((d, i) => {
    if (i === days.length - 1) return "Today";
    const date = new Date(`${d}T00:00:00Z`);
    return i === 0 || date.getUTCDate() === 1 ? dayAndMonth.format(date) : String(date.getUTCDate());
  });
}

const stateLabels: Record<AgentRow["state"], string> = {
  running: "Running",
  planning: "Planning, no strategy yet",
  paused: "Paused",
  stopped: "Not running",
};

/** stateLabel says what an agent is doing, in the owner's words. */
export const stateLabel = (state: AgentRow["state"]) => stateLabels[state];

/** memory shows bytes as MB under a gigabyte and GB above: "312 MB", "1.05 GB". */
export function memory(bytes: number): string {
  const mb = bytes / 2 ** 20;
  return mb < 1024 ? `${Math.round(mb)} MB` : `${(mb / 1024).toFixed(2)} GB`;
}

/** processor shows tenths of a percent of one core as a percentage: 88 → "8.8%". */
export const processor = (milli: number) => `${(milli / 10).toFixed(1)}%`;

/** finding is the Overview's one sentence: what waits on the owner, and across how many agents. */
export function finding(needsTotal: number, agents: AgentRow[]): string {
  if (needsTotal === 0) return "Nothing is waiting on you.";
  const waiting = agents.filter((a) => a.needs_you > 0).length;
  const items = needsTotal === 1 ? "1 item waits" : `${needsTotal} items wait`;
  return waiting > 0 ? `${items} on you across ${waiting === 1 ? "1 agent" : `${waiting} agents`}.` : `${items} on you.`;
}

/** clock shows a time of day as the stamps do: "11:44". */
export const clock = (at: string) => new Date(at).toLocaleTimeString("en-GB", { hour: "2-digit", minute: "2-digit" });
