import { Activity, BarChart3, Bot, Compass, Cpu, FileText, FlaskConical, Globe, House, Inbox, Lightbulb, ListChecks, Megaphone, MessageSquare, Plug, Radio, Settings, ShieldCheck, UserRound, Users, type LucideIcon } from "lucide-react";

/** A NavEntry is one sidebar link; to is relative to its scope's root ("" is the scope's overview). */
export interface NavEntry {
  to: string;
  label: string;
  icon: LucideIcon;
}

/**
 * nav is the sidebar's entries by scope: "all" for every agent together,
 * "agent" for one agent. Shared and append-only: each slice adds the entries
 * for its screens and never reorders or removes another's.
 */
export const nav: { all: NavEntry[]; agent: NavEntry[] } = {
  all: [
    { to: "", label: "Overview", icon: House },
    { to: "needs", label: "Needs you", icon: Inbox },
    { to: "agents", label: "Agents", icon: Bot },
    { to: "browsers", label: "Browsers", icon: Globe },
    { to: "publishing", label: "Publishing", icon: Radio },
    { to: "resources", label: "Resources", icon: Cpu },
    { to: "account", label: "Account", icon: UserRound },
  ],
  agent: [
    { to: "", label: "Overview", icon: House },
    { to: "approvals", label: "Approvals", icon: ListChecks },
    { to: "inbox", label: "Inbox", icon: Inbox },
    { to: "leads", label: "Leads", icon: Users },
    { to: "campaigns", label: "Campaigns", icon: Megaphone },
    { to: "posts", label: "Posts", icon: MessageSquare },
    { to: "channels", label: "Channels", icon: Plug },
    { to: "brief", label: "Brief", icon: FileText },
    { to: "strategy", label: "Strategy", icon: Compass },
    { to: "experiments", label: "Experiments", icon: FlaskConical },
    { to: "quality", label: "Quality", icon: ShieldCheck },
    { to: "suggestions", label: "Suggestions", icon: Lightbulb },
    { to: "costs", label: "Costs", icon: BarChart3 },
    { to: "system", label: "System", icon: Activity },
    { to: "settings", label: "Settings", icon: Settings },
  ],
};

// An agent ID is ag_ and 12 lowercase base32 characters (architecture-web §6.1).
const agentPath = /^\/agents\/(ag_[a-z2-7]{12})(?:\/|$)/;

/** agentOf returns the agent whose scope path is in, or null in the "All agents" scope. */
export function agentOf(path: string): string | null {
  return agentPath.exec(path)?.[1] ?? null;
}

/** scopePath is the address of an entry in the given scope. */
export function scopePath(agent: string | null, to: string): string {
  const root = agent ? `/agents/${agent}` : "";
  return to ? `${root}/${to}` : root || "/";
}
