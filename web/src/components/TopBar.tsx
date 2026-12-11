import { useQuery } from "@tanstack/react-query";
import { LogOut, Menu, Search } from "lucide-react";
import { useNavigate } from "react-router";
import { api } from "../api/client";
import { scopePath } from "../nav";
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

/**
 * TopBar has the menu button on a phone, the search box in one agent's
 * scope (leads by name or domain; no query spans agents), and the account.
 */
export function TopBar({ agent, onMenu }: { agent: string | null; onMenu: () => void }) {
  const navigate = useNavigate();
  const { data: me } = useQuery({ queryKey: ["me"], queryFn: () => api<{ email: string }>("/api/auth/me") });

  return (
    <header className="flex h-(--topbar-height) items-center gap-3 px-3 frame:pr-6 frame:pl-4">
      <Button variant="ghost" size="icon" aria-label="Open menu" onClick={onMenu} className="frame:hidden">
        <Menu />
      </Button>
      {agent && (
        <form
          role="search"
          className="mx-auto hidden h-8 max-w-[520px] flex-1 items-center gap-2 rounded-control border bg-surface px-2.5 text-faint frame:flex"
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
            placeholder="Search leads by name or domain"
            className="h-full min-w-0 flex-1 bg-transparent text-ink outline-none placeholder:text-faint"
          />
        </form>
      )}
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
