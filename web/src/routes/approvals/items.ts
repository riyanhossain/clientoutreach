import type { Step } from "../../components/SequenceStrip";

// The shapes of GET /api/agents/{id}/approvals and /approvals/{aid} (internal/api/approvals*.go).

export type Kind = "sequence" | "reply" | "spot" | "social";

export interface Queue {
  total: number;
  oldest_wait: string;
  counts: Record<"all" | Kind, number>;
  waiting_posts?: { count: number; text: string };
  groups: { kind: Kind; title: string; items: Row[] }[];
}

export interface Row {
  id: number;
  name: string;
  urgent: boolean;
  when: string;
  line: string;
}

export type Tone = "neutral" | "positive" | "negative";

export interface Item {
  id: number;
  kind: Kind;
  pending: boolean;
  name: string;
  place: string;
  to?: string;
  score: number;
  scored: boolean;
  score_reason: string;
  checked: boolean;
  // built_on marks the one quote or finding email 1 is built on, when the draft names one.
  findings: { code: string; label: string; detail: string; built_on?: boolean }[];
  quotes: { quote: string; page_url: string; bears_on: string; built_on?: boolean }[];
  campaign?: string;
  campaign_id?: number;
  variant?: string;
  planned?: string;
  today: number;
  inbound?: {
    from: string;
    when: string;
    class: string;
    class_label: string;
    class_tone: Tone;
    summary: string;
    body: string;
  };
  messages: Message[];
  blocked: boolean;
  first_sent?: string;
  trusted_since?: string;
  social?: {
    action_badge: string;
    reply_class?: string;
    reply_tone?: Tone;
    signal?: {
      label: string;
      tone: Tone;
      when?: string;
      context?: string;
      quote?: string;
      summary?: string;
      allows: string;
      url?: string;
      short_url?: string;
    };
  };
  reject_picks: string[];
}

export interface Message {
  id: number;
  heading: string;
  planned?: string;
  day: number;
  rule?: string;
  subject: string;
  body: string;
  footer?: string;
  same_footer: boolean;
  words: number;
  locked: boolean;
  read_only: boolean;
  sent: boolean;
  problems: string[];
}

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`;

function andList(words: string[]): string {
  return words.length > 1 ? `${words.slice(0, -1).join(", ")} and ${words[words.length - 1]}` : (words[0] ?? "");
}

/** summary is the screen's one-line finding: "4 to decide: 2 replies, 1 spot check and 1 new sequence. …" */
export function summary(q: Queue): string {
  if (q.total === 0) return "Nothing to decide. New drafts appear here before anything is sent.";
  const parts = [
    q.counts.reply && plural(q.counts.reply, "reply", "replies"),
    q.counts.spot && plural(q.counts.spot, "spot check", "spot checks"),
    q.counts.sequence && plural(q.counts.sequence, "new sequence", "new sequences"),
    q.counts.social && plural(q.counts.social, "social item", "social items"),
  ].filter((p): p is string => !!p);
  return `${q.total} to decide: ${andList(parts)}. The oldest has waited ${q.oldest_wait}.`;
}

/** tabDate is the short day beside an email's tab: "today", "Fri 20 Nov" or "sent". */
export function tabDate(m: Message): string {
  if (m.sent) return "sent";
  if (!m.planned) return "";
  return m.planned.startsWith("Today") ? "today" : m.planned.replace(/^Day \d+, /, "");
}

/** plan is the sequence strip of an item's emails, and its note: "3 emails over 10 days". */
export function plan(item: Item): { days: number; steps: Step[]; note: string } {
  const last = Math.max(0, ...item.messages.map((m) => m.day));
  const steps = item.messages.map(
    (m, i): Step => ({
      day: m.day,
      kind: m.sent ? "sent" : "planned",
      label: `Email ${i + 1}, ${m.planned ?? ""}`,
      tag: m.sent ? "Sent" : m.day === item.today ? "Today" : `Day ${m.day}`,
    }),
  );
  const emails = plural(item.messages.length, "email", "emails");
  return { days: Math.max(last, item.today, 1), steps, note: last ? `${emails} over ${last} days` : emails };
}

/** bearsOn is the owner's words for what a quote bears on. */
export function bearsOn(code: string): string {
  return { what: "What they do", who: "Who they serve", need: "Visible need" }[code] ?? "Quote";
}

/** approveLabel names the one primary action for an item's kind. */
export function approveLabel(kind: Kind): string {
  return { reply: "Approve reply", spot: "Looks right", sequence: "Approve sequence", social: "Approve" }[kind];
}
