// The Channels screen's data (GET /api/agents/{id}/channels) and what a
// test, a save or a resume answers. Words come from the server.

export type Tone = "neutral" | "positive" | "negative" | "warning";

/** TestResult is what a connection test, a save or a resume found, in the owner's words. */
export interface TestResult {
  ok: boolean;
  lines?: string[];
}

export interface EmailChannel {
  status: "ok" | "stopped" | "disabled";
  reason: string;
  last_success: string;
  first_sent: number;
  first_cap: number;
  ramp: string;
  today: { label: string; sent: number; cap: number }[];
}

export interface UnresolvedRow {
  id: number;
  kind: "email" | "post" | "browser";
  network?: string;
  action?: string;
  excerpt?: string;
  lead?: string;
  subject?: string;
  step_no?: number;
  at: string;
}

export interface BrowserChannel {
  network: string;
  label: string;
  head_pill: string;
  head_tone: Tone;
  channel_pill: string;
  channel_tone: Tone;
  shared: boolean;
  has_account: boolean;
  state_label: string;
  state_tone: Tone;
  summary: string;
  last_inbox_read: string;
  waiting_drafts: number;
  can_turn_on: boolean;
  actions: { label: string; note: string; used: number; cap: number }[];
}

export interface SocialNetworkRow {
  network: string;
  label: string;
  pill: string;
  tone: Tone;
  note: string;
  sent: number;
  cap: number;
  can_resume: boolean;
  action_label: string;
}

export interface ChannelsView {
  email: EmailChannel;
  unresolved: UnresolvedRow[];
  browser_channels: BrowserChannel[];
  show_social: boolean;
  networks: SocialNetworkRow[];
  posts_today: number;
  days: number[];
  bounces: number[];
  stops: number[];
  bounce_total: number;
  stop_total: number;
}
