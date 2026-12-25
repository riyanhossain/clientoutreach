import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { House } from "lucide-react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { navGroups, Sidebar } from "./Sidebar";

afterEach(() => vi.unstubAllGlobals());

const agent = "ag_7k2m4x4qpz3c";

test("navGroups keeps nav's order and starts a group where the label changes", () => {
  const entry = (label: string, group?: string) => ({ to: label.toLowerCase(), label, icon: House, group });
  const groups = navGroups([
    entry("Overview"),
    entry("Approvals", "Outreach"),
    entry("Inbox", "Outreach"),
    entry("Channels", "Setup"),
    entry("Leads", "Outreach"),
  ]);
  expect(groups.map((g) => [g.label, g.entries.map((e) => e.label)])).toEqual([
    [undefined, ["Overview"]],
    ["Outreach", ["Approvals", "Inbox"]],
    ["Setup", ["Channels"]],
    ["Outreach", ["Leads"]],
  ]);
});

test("a badge shows only when its count is above zero", async () => {
  // The counts sit under the screens' own keys; anything fetched instead would carry no count.
  vi.stubGlobal("fetch", vi.fn(async () => new Response('{"agents":[]}', { status: 200 })));
  const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
  client.setQueryData(["approvals", agent, "all"], { counts: { all: 0 } });
  client.setQueryData(["alerts", agent], { alerts: [{ read: false }, { read: true }] });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/agents/${agent}`]}>
        <Sidebar agent={agent} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  expect(await screen.findByRole("link", { name: "Inbox 1" })).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Approvals" })).toBeInTheDocument();
});
