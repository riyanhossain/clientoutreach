import { useQuery } from "@tanstack/react-query";
import { ChevronsUpDown, Layers, Search } from "lucide-react";
import { Fragment } from "react";
import { Link, NavLink, useNavigate } from "react-router";
import { api, ApiError } from "../api/client";
import { nav, type NavEntry, scopePath } from "../nav";
import { Mark } from "./Mark";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./ui/dropdown-menu";

/** An agent as the switcher lists it (GET /api/agents, CO-156). */
interface AgentEntry {
  id: string;
  name: string;
}

/** listAgents reads the agents for the switcher and the breadcrumb; a 404 reads as none. */
export async function listAgents(): Promise<AgentEntry[]> {
  try {
    return (await api<{ agents: AgentEntry[] }>("/api/agents")).agents;
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return [];
    throw err;
  }
}

/** navGroups splits the entries, in nav's order, wherever the group label changes. */
export function navGroups(entries: NavEntry[]): { label?: string; entries: NavEntry[] }[] {
  const groups: { label?: string; entries: NavEntry[] }[] = [];
  for (const e of entries) {
    const last = groups.at(-1);
    if (last && last.label === e.group) last.entries.push(e);
    else groups.push({ label: e.group, entries: [e] });
  }
  return groups;
}

// Each count comes from the query its own screen makes, under the same key, so nothing is fetched twice.
function useBadges(agent: string | null): Record<string, number> {
  const approvals = useQuery({
    queryKey: ["approvals", agent, "all"],
    queryFn: () => api<{ counts: { all: number } }>(`/api/agents/${agent}/approvals?kind=all`),
    enabled: agent !== null,
  });
  const alerts = useQuery({
    queryKey: ["alerts", agent],
    queryFn: () => api<{ alerts: { read: boolean }[] }>(`/api/agents/${agent}/alerts`),
    enabled: agent !== null,
  });
  const needs = useQuery({
    queryKey: ["needs"],
    queryFn: () => api<{ needs?: unknown[] | null }>("/api/needs"),
    enabled: agent === null,
  });
  if (!agent) return { needs: needs.data?.needs?.length ?? 0 };
  return {
    approvals: approvals.data?.counts.all ?? 0,
    inbox: alerts.data?.alerts.filter((a) => !a.read).length ?? 0,
  };
}

const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => [...w][0])
    .join("")
    .toUpperCase();

/**
 * Sidebar holds the mark, the leads search in one agent's scope, the
 * navigation in its groups, and the agent switcher at the bottom. Collapsed,
 * it shows icons only and each entry keeps its name for a screen reader.
 */
export function Sidebar({ agent, collapsed = false }: { agent: string | null; collapsed?: boolean }) {
  const navigate = useNavigate();
  const { data: agents = [] } = useQuery({ queryKey: ["agents"], queryFn: listAgents });
  const badges = useBadges(agent);
  const name = agent ? (agents.find((a) => a.id === agent)?.name ?? "Agent") : "All agents";
  const hideWhenCollapsed = collapsed ? "sr-only" : "truncate";

  return (
    <div className={`flex h-full flex-col gap-0.5 overflow-y-auto pb-3 ${collapsed ? "px-2" : "px-3"}`}>
      <div
        className={`flex h-(--topbar-height) flex-none items-center gap-2.5 px-2 text-[15px] font-semibold ${collapsed ? "justify-center" : ""}`}
      >
        <Mark />
        <span className={hideWhenCollapsed}>Outreach</span>
      </div>
      {agent && !collapsed && (
        <form
          role="search"
          className="mt-1 mb-2.5 flex h-8 flex-none items-center gap-2 rounded-control border px-2.5 text-faint focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-accent"
          onSubmit={(e) => {
            e.preventDefault();
            const q = new FormData(e.currentTarget).get("q");
            navigate(`${scopePath(agent, "leads")}?${new URLSearchParams({ q: String(q ?? "") })}`);
          }}
        >
          <Search className="size-3.5 flex-none" />
          <input
            name="q"
            aria-label="Search leads"
            placeholder="Search leads"
            className="h-full min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-faint"
          />
        </form>
      )}
      <nav aria-label="Main" className="grid gap-0.5">
        {navGroups(agent ? nav.agent : nav.all).map((g, i) => (
          <Fragment key={i}>
            {g.label &&
              (collapsed ? (
                <div aria-hidden="true" className="mx-2 my-2 border-t" />
              ) : (
                <div className="px-2 pt-3.5 pb-1 text-label font-medium text-faint">{g.label}</div>
              ))}
            {g.entries.map((e) => {
              const n = badges[e.to] ?? 0;
              return (
                <NavLink
                  key={e.to}
                  to={scopePath(agent, e.to)}
                  end={e.to === ""}
                  className={`group relative flex h-8 items-center gap-2.5 rounded-control px-2 hover:bg-raised aria-[current=page]:bg-active aria-[current=page]:font-medium ${collapsed ? "justify-center" : ""}`}
                >
                  <e.icon className="size-4 flex-none text-muted group-aria-[current=page]:text-accent" strokeWidth={1.75} />
                  <span className={hideWhenCollapsed}>{e.label}</span>
                  {n > 0 && (
                    <>
                      {" "}
                      <span
                        className={
                          collapsed
                            ? "absolute top-1 right-1 size-2 rounded-full bg-primary"
                            : "ml-auto h-4.5 min-w-4.5 rounded-full bg-primary px-1.25 text-center text-label leading-4.5 font-semibold text-primary-ink tabular-nums"
                        }
                      >
                        {collapsed ? <span className="sr-only">{n}</span> : n}
                      </span>
                    </>
                  )}
                </NavLink>
              );
            })}
          </Fragment>
        ))}
      </nav>
      <div className="mt-auto flex-none pt-3">
        <DropdownMenu>
          <DropdownMenuTrigger
            aria-label="Switch agent"
            className="flex w-full items-center gap-2.5 rounded-card border bg-surface p-2 text-left"
          >
            <span className="grid size-7 flex-none place-items-center rounded-control bg-avatar text-label font-semibold text-avatar-ink">
              {agent ? initials(name) : <Layers className="size-3.5" />}
            </span>
            {!collapsed && (
              <>
                <span className="grid min-w-0 leading-4.5">
                  <b className="truncate font-medium">{name}</b>
                  <span className="truncate text-small text-muted">
                    {agent ?? (agents.length === 1 ? "1 agent" : `${agents.length} agents`)}
                  </span>
                </span>
                <ChevronsUpDown className="ml-auto size-3.5 flex-none text-muted" />
              </>
            )}
          </DropdownMenuTrigger>
          <DropdownMenuContent side="top" align="start" className={collapsed ? undefined : "w-(--radix-dropdown-menu-trigger-width)"}>
            <DropdownMenuItem asChild>
              <Link to="/">All agents</Link>
            </DropdownMenuItem>
            {agents.map((a) => (
              <DropdownMenuItem key={a.id} asChild>
                <Link to={scopePath(a.id, "")} className="truncate">
                  {a.name}
                </Link>
              </DropdownMenuItem>
            ))}
          </DropdownMenuContent>
        </DropdownMenu>
      </div>
    </div>
  );
}
