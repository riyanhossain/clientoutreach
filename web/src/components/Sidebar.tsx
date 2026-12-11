import { useQuery } from "@tanstack/react-query";
import { ChevronDown } from "lucide-react";
import { Link, NavLink } from "react-router";
import { api, ApiError } from "../api/client";
import { nav, scopePath } from "../nav";
import { Brand } from "./Mark";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "./ui/dropdown-menu";

/** An agent as the switcher lists it (GET /api/agents, CO-156). */
interface AgentEntry {
  id: string;
  name: string;
}

// Until GET /api/agents exists it answers 404, and the switcher offers "All agents" alone.
async function listAgents(): Promise<AgentEntry[]> {
  try {
    return (await api<{ agents: AgentEntry[] }>("/api/agents")).agents;
  } catch (err) {
    if (err instanceof ApiError && err.status === 404) return [];
    throw err;
  }
}

/** Sidebar holds the mark, the agent switcher and the navigation for the current scope. */
export function Sidebar({ agent }: { agent: string | null }) {
  const { data: agents = [] } = useQuery({ queryKey: ["agents"], queryFn: listAgents });
  const current = agents.find((a) => a.id === agent);
  const entries = agent ? nav.agent : nav.all;

  return (
    <div className="flex h-full flex-col gap-0.5 overflow-auto px-3 pt-3 pb-4">
      <div className="mb-2 px-2">
        <Brand />
      </div>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label="Switch agent"
          className="mb-2 flex w-full items-center gap-2.5 rounded-card border bg-surface p-2 text-left"
        >
          <span className="grid min-w-0 leading-[18px]">
            <b className="truncate font-medium">{agent ? (current?.name ?? "Agent") : "All agents"}</b>
            <span className="text-small text-muted">
              {agent ? agent : agents.length === 1 ? "1 agent" : `${agents.length} agents`}
            </span>
          </span>
          <ChevronDown className="ml-auto size-3.5 flex-none text-muted" />
        </DropdownMenuTrigger>
        <DropdownMenuContent align="start" className="w-(--radix-dropdown-menu-trigger-width)">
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
      <nav aria-label="Main" className="grid gap-0.5">
        {entries.map((e) => (
          <NavLink
            key={e.to}
            to={scopePath(agent, e.to)}
            end={e.to === ""}
            className="flex h-8 items-center gap-2.5 rounded-card px-2 text-muted hover:bg-raised hover:text-ink aria-[current=page]:bg-active aria-[current=page]:text-ink"
          >
            <e.icon className="size-4 flex-none" strokeWidth={1.5} />
            <span>{e.label}</span>
          </NavLink>
        ))}
      </nav>
    </div>
  );
}
