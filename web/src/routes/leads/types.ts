import type { StripData } from "./format";

/** LeadDetail is GET /api/agents/{id}/leads/{lid}. */
export interface LeadDetail {
  lead: {
    id: number;
    name: string;
    place: string;
    website: string;
    segment: string;
    source: string;
    stage: string;
    stage_label: string;
    score: number | null;
    score_reason: string;
  };
  stages: { value: string; label: string }[];
  conversation: {
    id: number;
    direction: "in" | "out";
    channel: string;
    step_no: number;
    from: string;
    to: string;
    subject: string;
    body: string;
    at: string;
    class: string;
    class_label: string;
  }[];
  answer: { item_id: number; message_id: number; subject: string; body: string; since: string } | null;
  timeline: { at: string; mark: Mark; title: string; note: string; result: string; body: string; show_label: string }[];
  strip: StripData | null;
  checked: boolean;
  findings: { label: string; detail: string }[];
  quotes: {
    bears_on: string;
    bears_label: string;
    quote: string;
    page_url: string;
    page_label: string;
    safe_url: boolean;
    found_at: string;
  }[];
  evidence_from: string;
  contacts: { label: string; value: string; note: string }[];
  signals: {
    kind: string;
    label: string;
    reply_class: string;
    reply_label: string;
    at: string | null;
    note: string;
    allows: string;
    quote: string;
    url: string;
  }[];
  signal_network: string;
  signal_rules: { kind: string; label: string; allows: string }[];
}

export type Mark = "sent" | "planned" | "reply" | "cancelled" | "you";
