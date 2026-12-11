import { count } from "../../lib/format";
import { memory, processor } from "../overview/figures";

// The JSON of GET /api/environments and GET /api/environments/{slot}, and the
// words the Browsers screens make of it.

export interface Actions {
  comment: number;
  connect: number;
  message: number;
}

export interface Account {
  network: string;
  label: string;
  state: "signed_out" | "read_only" | "live" | "stopped";
  stop_reason: string;
  terms_accepted_at: string | null;
  signed_in_at: string | null;
  live_at: string | null;
  stopped_at: string | null;
  ramp_day: number;
  ramp_days: number;
  caps: Actions;
  full_caps: Actions;
  read_limits: { search: number; inbox: number };
}

export interface EnvAgent {
  id: string;
  name: string;
  comments: number;
  connects: number;
  messages: number;
}

export interface Environment {
  slot: number;
  name: string;
  running: boolean;
  sample: { at: string; mem_bytes: number; cpu_milli: number } | null;
  rx_bytes: number;
  tx_bytes: number;
  agents: EnvAgent[];
  turn: { owner: boolean; agent_id?: string; agent_name?: string } | null;
  accounts: Account[];
}

export interface EnvironmentsData {
  updated_at: string;
  max: number;
  environments: Environment[];
  agents: { id: string; name: string; env_slot: number }[];
}

export interface EnvironmentData {
  updated_at: string;
  environment: Environment;
  add_networks: { name: string; label: string }[];
}

const browserPath = /^\/browsers\/([1-5])(?:\/|$)/;

/** slotOf is the browser place in path, 1 to 5, or null: never anything else goes into an API path. */
export function slotOf(path: string): number | null {
  const m = browserPath.exec(path);
  return m ? Number(m[1]) : null;
}

/** joinNames lists names in a sentence: "A", "A and B", "A, B and C". */
export function joinNames(names: string[]): string {
  if (names.length < 2) return names[0] ?? "";
  return `${names.slice(0, -1).join(", ")} and ${names[names.length - 1]}`;
}

const hm = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit" });
const day = new Intl.DateTimeFormat("en-GB", { weekday: "short", day: "numeric", month: "short" });

/** when is a moment as the owner reads it: "today, 10:48", "Wed 2 Dec, 17:20", or a dash. */
export function when(at: string | null, now: Date): string {
  if (!at) return "—";
  const t = new Date(at);
  return t.toDateString() === now.toDateString() ? `today, ${hm.format(t)}` : `${day.format(t)}, ${hm.format(t)}`;
}

/** clockOf is a moment's time of day: "10:48". */
export const clockOf = (at: string) => hm.format(new Date(at));

const stopShort: Record<string, string> = {
  login: "asked to sign in again",
  verification: "asked for a verification step",
  warning: "showed an unusual-activity warning",
  page_changed: "page layout was not recognised",
};

/** stopReasonShort is why an account stopped, in a few words. */
export const stopReasonShort = (reason: string) => stopShort[reason] ?? "needs attention";

/** stopReasonDetail says what the network showed, and that Outreach stopped at once. */
export function stopReasonDetail(label: string, reason: string): string {
  const stopped = "Outreach stopped this account at once for every agent using it";
  switch (reason) {
    case "login":
      return `${label} showed a sign-in page instead of the signed-in feed because the session expired or was signed out elsewhere. ${stopped}, without retrying.`;
    case "verification":
      return `${label} asked for a verification code, puzzle or security check. Outreach never tries to solve or bypass one; it stopped this account at once for every agent using it.`;
    case "warning":
      return `${label} showed a notice warning about automated or unusual activity on the account. ${stopped}. Read the notice in the browser view before deciding whether to use this account again.`;
    case "page_changed":
      return `${label} changed a page so Outreach could not recognise where to read or click safely. ${stopped}.`;
  }
  return `${stopped}.`;
}

/** accountState is an account's state pill. */
export function accountState(a: Account): { label: string; tone: "positive" | "negative" | "neutral" } {
  switch (a.state) {
    case "live":
      return { label: "Live", tone: "positive" };
    case "read_only":
      return { label: "Reading only", tone: "neutral" };
    case "stopped":
      return { label: `Stopped: ${stopReasonShort(a.stop_reason)}`, tone: "negative" };
  }
  return { label: "Signed out", tone: "neutral" };
}

/** turnOf is who is in the browser now, and a note on what that means. */
export function turnOf(e: Environment): { label: string; note: string; owner: boolean } {
  if (e.turn?.owner) return { label: "You're in the view", note: "Agents wait while you have the browser view open", owner: true };
  if (e.turn) {
    const name = e.turn.agent_name || "An agent";
    return { label: `${name} has the turn`, note: "Up to 2 minutes per turn", owner: false };
  }
  return { label: "Free", note: e.running ? "No agent holds a turn" : "Browser is stopped", owner: false };
}

/** agentsText names the agents that use an environment. */
export const agentsText = (e: Environment) => joinNames(e.agents.map((a) => a.name)) || "Not used by an agent yet";

/** actionsToday sums the agents' browser actions today, per action, and says who did them. */
export function actionsToday(e: Environment): { used: Actions; by: Record<keyof Actions, string> } {
  const used = { comment: 0, connect: 0, message: 0 };
  const by: Record<keyof Actions, string[]> = { comment: [], connect: [], message: [] };
  for (const a of e.agents) {
    const done: [keyof Actions, number][] = [
      ["comment", a.comments],
      ["connect", a.connects],
      ["message", a.messages],
    ];
    for (const [k, n] of done) {
      used[k] += n;
      if (n > 0) by[k].push(`${a.name}: ${n}`);
    }
  }
  return { used, by: { comment: by.comment.join(", "), connect: by.connect.join(", "), message: by.message.join(", ") } };
}

/** fullCapDate is the day an account live since liveAt reaches its full caps. */
export function fullCapDate(a: Account): string {
  const live = a.live_at ? new Date(a.live_at) : new Date();
  live.setDate(live.getDate() + a.ramp_days);
  return live.toLocaleDateString("en-GB", { day: "numeric", month: "short" });
}

/** accountNote is an account's line in the list of environments. */
export function accountNote(a: Account, e: Environment, now: Date): string {
  switch (a.state) {
    case "live": {
      const { used } = actionsToday(e);
      const ramp = a.ramp_day <= a.ramp_days ? `ramp day ${a.ramp_day} of ${a.ramp_days}` : "full caps";
      return `${used.comment} of ${a.caps.comment} comments, ${used.connect} of ${a.caps.connect} requests, ${used.message} of ${a.caps.message} messages today · ${ramp}`;
    }
    case "read_only":
      return a.signed_in_at
        ? `Sign-in checked ${when(a.signed_in_at, now)} · reading posts and inbox only`
        : "Reading posts and inbox only";
    case "stopped":
      return a.stopped_at
        ? `Stopped ${when(a.stopped_at, now)} · sign in through the browser view, then press "I've signed in"`
        : `Sign in through the browser view, then press "I've signed in"`;
  }
  return `Terms accepted ${when(a.terms_accepted_at, now)} · sign in to begin`;
}

/** runningText is an environment's state and reading: "Running · 310 MB · 0.9% CPU". */
export function runningText(e: Environment): string {
  if (!e.running) return "Stopped · 0 MB";
  if (!e.sample) return "Running · waiting for a reading";
  return `Running · ${memory(e.sample.mem_bytes)} · ${processor(e.sample.cpu_milli)} CPU`;
}

/** listFinding is the Browsers screen's one sentence. */
export function listFinding(envs: Environment[], max: number): string {
  if (envs.length === 0) return "No browsers set up yet. Create one when you want an agent to use a browser channel.";
  const running = envs.filter((e) => e.running);
  const mem = running.reduce((sum, e) => sum + (e.sample?.mem_bytes ?? 0), 0);
  const verb = running.length === 1 ? "1 is running" : `${running.length} running`;
  const s = `${envs.length} of ${max} browsers set up; ${verb} and using ${memory(mem)} of memory.`;
  for (const e of envs) {
    const stopped = e.accounts.find((a) => a.state === "stopped");
    if (stopped) return `${s} ${stopped.label} is stopped on ${e.name} and waiting for you to sign in again.`;
  }
  return s;
}

/** listTotals are the Browsers screen's four figures. */
export function listTotals(envs: Environment[], max: number) {
  const running = envs.filter((e) => e.running);
  const states = envs.flatMap((e) => e.accounts.map((a) => a.state));
  const n = (state: Account["state"]) => states.filter((s) => s === state).length;
  const other = [
    [n("read_only"), "reading only"],
    [n("signed_out"), "signed out"],
    [n("stopped"), "stopped"],
  ]
    .filter(([c]) => c)
    .map(([c, what]) => `${c} ${what}`);
  const held = envs.filter((e) => e.turn);
  const free = max - envs.length;
  return {
    running: running.length,
    freeNote: free > 0 ? `${free} ${free === 1 ? "place" : "places"} free of ${max}` : `All ${max} places in use`,
    mem: running.reduce((sum, e) => sum + (e.sample?.mem_bytes ?? 0), 0),
    cpu: running.reduce((sum, e) => sum + (e.sample?.cpu_milli ?? 0), 0),
    live: n("live"),
    accountsNote: other.length ? other.join(", ") : n("live") ? "No other accounts" : "No accounts added yet",
    turns: held.length,
    turnsNote: held.length
      ? held.map((e) => (e.turn?.owner ? `you're in ${e.name}` : turnOf(e).label)).join(" · ")
      : "No agent holds a turn right now",
  };
}

/** envFinding is one environment's sentence: running for whom, and each account's state. */
export function envFinding(e: Environment): string {
  const n = e.agents.length;
  const bold = !e.running
    ? "Stopped."
    : n === 0
      ? "Running and not used by an agent yet."
      : n === 1
        ? "Running for 1 agent."
        : `Running and shared by ${count(n)} agents.`;
  const rest = e.accounts.map((a) => {
    switch (a.state) {
      case "stopped":
        return `${a.label} is stopped (${stopReasonShort(a.stop_reason)}) and waiting for you to sign in again.`;
      case "live":
        return a.ramp_day <= a.ramp_days
          ? `${a.label} is live on ramp day ${a.ramp_day} of ${a.ramp_days}.`
          : `${a.label} is live at full caps.`;
      case "read_only":
        return `${a.label} is in Reading only.`;
    }
    return `${a.label} is signed out.`;
  });
  if (e.turn) rest.push(`${turnOf(e).label}.`);
  return [bold, ...rest].join(" ");
}
