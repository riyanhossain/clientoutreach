import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, ChevronRight, LogOut, Menu, PanelLeft } from "lucide-react";
import { Fragment } from "react";
import { Link, useLocation, useNavigate } from "react-router";
import { api } from "../api/client";
import { agentOf, nav, scopePath } from "../nav";
import { listAgents } from "./Sidebar";
import { Button } from "./ui/button";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "./ui/dropdown-menu";

async function signOut() {
  await api("/api/auth/sign-out", { method: "POST" });
  // a full load drops every cached answer along with the session
  location.assign("/sign-in");
}

/** A Crumb is one step of the breadcrumb, a link when it has a to. */
export interface Crumb {
  label: string;
  to?: string;
}

/**
 * crumbsOf is the breadcrumb for path: the scope (the agent's name or "All
 * agents"), then the nav entry the path starts with, linked when the path
 * goes deeper. It stops at the section, so no page has to name its item.
 */
export function crumbsOf(path: string, agentName: string): Crumb[] {
  const agent = agentOf(path);
  const root = scopePath(agent, "");
  const scope = { label: agent ? agentName : "All agents", to: root };
  const parts = (agent ? path.slice(root.length) : path).split("/").filter(Boolean);
  const entry = (agent ? nav.agent : nav.all).find((e) => (e.to ? e.to === parts[0] : parts.length === 0));
  if (!entry) return [scope];
  return [scope, parts.length > 1 ? { label: entry.label, to: scopePath(agent, entry.to) } : { label: entry.label }];
}

/**
 * TopBar has the menu button on a phone; from the frame width up the sidebar
 * toggle and back and forward; then the breadcrumb, and the account.
 */
export function TopBar({
  agent,
  onMenu,
  menuOpen = false,
  collapsed = false,
  onToggle,
}: {
  agent: string | null;
  onMenu: () => void;
  menuOpen?: boolean;
  collapsed?: boolean;
  onToggle?: () => void;
}) {
  const navigate = useNavigate();
  const { pathname } = useLocation();
  const { data: me } = useQuery({ queryKey: ["me"], queryFn: () => api<{ email: string }>("/api/auth/me") });
  const { data: agents = [] } = useQuery({ queryKey: ["agents"], queryFn: listAgents });
  const crumbs = crumbsOf(pathname, agents.find((a) => a.id === agent)?.name ?? "Agent");
  const wide = "hidden frame:inline-flex";

  return (
    <header className="flex h-(--topbar-height) flex-none items-center gap-1 border-b pr-3 pl-2 frame:pr-5 frame:pl-3">
      <Button variant="ghost" size="icon" aria-label="Open menu" aria-expanded={menuOpen} onClick={onMenu} className="frame:hidden">
        <Menu />
      </Button>
      <Button
        variant="ghost"
        size="icon"
        aria-label={collapsed ? "Expand the sidebar" : "Collapse the sidebar"}
        onClick={onToggle}
        className={wide}
      >
        <PanelLeft />
      </Button>
      <Button variant="ghost" size="icon" aria-label="Back" onClick={() => navigate(-1)} className={wide}>
        <ChevronLeft />
      </Button>
      <Button variant="ghost" size="icon" aria-label="Forward" onClick={() => navigate(1)} className={wide}>
        <ChevronRight />
      </Button>
      <span aria-hidden="true" className="mx-2 hidden h-4.5 w-px flex-none bg-border frame:block" />
      <nav aria-label="Breadcrumb" className="flex min-w-0 items-center gap-1.5 whitespace-nowrap text-muted">
        {crumbs.map((c, i) => (
          <Fragment key={i}>
            {i > 0 && <ChevronRight aria-hidden="true" className="size-3.5 flex-none text-faint" />}
            {c.to ? (
              <Link to={c.to} className="truncate hover:text-ink">
                {c.label}
              </Link>
            ) : (
              <span aria-current="page" className="truncate text-ink">
                {c.label}
              </span>
            )}
          </Fragment>
        ))}
      </nav>
      <DropdownMenu>
        <DropdownMenuTrigger
          aria-label="Account"
          className="ml-auto grid size-7 flex-none place-items-center rounded-full bg-avatar text-small font-semibold text-avatar-ink uppercase"
        >
          {me?.email.charAt(0)}
        </DropdownMenuTrigger>
        <DropdownMenuContent align="end">
          {me && <DropdownMenuLabel>{me.email}</DropdownMenuLabel>}
          <DropdownMenuSeparator />
          <DropdownMenuItem onSelect={() => void signOut()}>
            <LogOut />
            Sign out
          </DropdownMenuItem>
        </DropdownMenuContent>
      </DropdownMenu>
    </header>
  );
}
