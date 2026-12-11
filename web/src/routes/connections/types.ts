// The Connections screen's data (GET /api/agents/{id}/connections). Every
// key, password and token in it is only a SecretState (R8-5).
import type { TestResult, Tone } from "../channels/types";

/** SecretState says whether a secret is kept and since when, never what it is. */
export interface SecretState {
  set: boolean;
  updated_at?: string;
}

export interface MailboxRow {
  id: number;
  address: string;
  way: string;
  state: string;
  tone: Tone;
  note: string;
  sent: number;
  cap: number;
  sent_note: string;
  paused: boolean;
  password: SecretState;
  /** warning names a missing SPF or DMARC record; the mailbox still sends. */
  warning: string;
}

export interface DomainPanel {
  domain: string;
  state: string;
  tone: Tone;
  checked_at: string;
  selector: string;
  checks: { what: string; record: string; problem: string; ok: boolean }[];
  checked: boolean;
  test_note: string;
  waiting: boolean;
  arrived: boolean;
}

export interface NetworkRow {
  network: string;
  name: string;
  pill?: string;
  tone?: Tone;
  note: string;
  chosen: boolean;
  unavailable: boolean;
}

export interface PublishingPanel {
  on: boolean;
  key: SecretState;
  posts_per_week: number;
  tested_at?: string;
  found?: string;
  networks: NetworkRow[];
}

export interface ConnectionsView {
  summary: string;
  cap_note: string;
  model: { provider: "openrouter" | "other"; base_url: string; key: SecretState; note: string };
  mailboxes: MailboxRow[];
  ramp_note: string;
  /** sent_today counts this agent's own-server messages to leads today, against the server's fixed ceiling. */
  server: { host: string; ipv4: string; sent_today: number; ceiling: number };
  domains: DomainPanel[];
  publishing: PublishingPanel;
  /** company_domain is fixed at install; no mailbox may send from it. Empty when none is set. */
  company_domain: string;
}

/** PublishingAnswer is a publishing test's or save's result, with the panel as it stands after it. */
export interface PublishingAnswer extends TestResult {
  publishing: PublishingPanel;
}
