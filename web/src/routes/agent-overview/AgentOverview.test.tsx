import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { AgentOverview } from "./AgentOverview";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";

function open(initialState: "running" | "paused", campaignsStatus = 200) {
  let state = initialState;
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === "/api/agents") {
      return json({ agents: [{ id: agentID, name: "Example agent", goal: "book_calls", state, created_at: "" }] });
    }
    if (path === `/api/agents/${agentID}/overview`) return json(overview);
    if (path === `/api/agents/${agentID}/campaigns?days=30`) return json(campaigns, campaignsStatus);
    if (path === `/api/agents/${agentID}/pause` || path === `/api/agents/${agentID}/resume`) {
      state = path.endsWith("/pause") ? "paused" : "running";
      return json({ id: agentID, state });
    }
    throw new Error(`Unexpected request: ${path} ${init?.method ?? "GET"}`);
  });
  vi.stubGlobal("fetch", fetch);
  const router = createMemoryRouter([{ path: "/agents/:id", element: <AgentOverview /> }], {
    initialEntries: [`/agents/${agentID}`],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { fetch, user: userEvent.setup() };
}

const overview = {
  updated_at: "2026-12-11T00:00:00Z",
  days: 30,
  pending: 0,
  urgent: 0,
  suggestions: 0,
  funnel: [
    { stage: "found", label: "Found", count: 0 },
    { stage: "qualified", label: "Qualified", count: 0 },
    { stage: "contacted", label: "Contacted", count: 0 },
    { stage: "replied", label: "Replied", count: 0 },
    { stage: "positive", label: "Positive", count: 0 },
    { stage: "call_booked", label: "Call booked", count: 0 },
  ],
  channels: [],
  needs: [],
  spend: { today_micros: 0, budget_micros: 0, period_micros: 0 },
  flights: [],
  strip_days: 14,
};

const rate = (words: string) => ({ count: 0, of: 0, low: 0, high: 0, words });

const campaigns = {
  days: 30,
  campaigns: [
    {
      id: 3,
      name: "Dentists, <b>Pacific</b> Northwest",
      status: "active",
      countries: ["United States"],
      contacted: 61,
      waiting: 3,
      replies: rate("15 per 100 (likely 8 to 26)"),
      positive: rate("8 per 100 (likely 4 to 18)"),
    },
    {
      id: 5,
      name: "Vets, British Columbia",
      status: "paused",
      countries: ["Canada"],
      contacted: 12,
      waiting: 0,
      replies: rate("2 of 12: too few to say"),
      positive: rate("1 of 12: too few to say"),
    },
  ],
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test.each([
  ["running", "Pause sending", "pause", "paused"],
  ["paused", "Resume", "resume", "running"],
] as const)("a %s agent shows %s and calls its %s route", async (initialState, buttonName, action, nextState) => {
  const { fetch, user } = open(initialState);

  const button = await screen.findByRole("button", { name: buttonName });
  if (initialState === "paused") {
    expect(screen.getByText("Paused: nothing new is drafted or sent; replies and opt-outs are still read")).toBeInTheDocument();
  }
  await user.click(button);

  await waitFor(() => {
    expect(screen.getByRole("button", { name: nextState === "running" ? "Pause sending" : "Resume" })).toBeInTheDocument();
  });
  expect(fetch).toHaveBeenCalledWith(`/api/agents/${agentID}/${action}`, expect.objectContaining({ method: "POST" }));
});

test("the campaigns summary lists each campaign with its status and rates", async () => {
  open("running");

  const panel = (await screen.findByRole("heading", { name: "Campaigns" })).closest("section") as HTMLElement;
  const rows = await within(panel).findAllByRole("row");
  const first = within(rows[1]);
  expect(first.getByRole("link", { name: "Dentists, <b>Pacific</b> Northwest" })).toHaveAttribute(
    "href",
    `/agents/${agentID}/campaigns/3`,
  );
  expect(first.getByText("Active")).toBeInTheDocument();
  expect(first.getByText("61")).toBeInTheDocument();
  expect(first.getByText("3 waiting")).toBeInTheDocument();
  expect(first.getByText("15 per 100 (likely 8 to 26)")).toBeInTheDocument();
  expect(first.getByText("8 per 100 (likely 4 to 18)")).toBeInTheDocument();
  expect(within(rows[2]).getByText("Paused")).toBeInTheDocument();
  expect(within(rows[2]).getByText("2 of 12: too few to say")).toBeInTheDocument();
  expect(within(panel).getByRole("link", { name: "All campaigns" })).toHaveAttribute("href", `/agents/${agentID}/campaigns`);
});

test("a failed campaigns read leaves the rest of the overview", async () => {
  open("running", 500);

  expect(await screen.findByText("The campaigns could not be read. Try again.")).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: "Overview" })).toBeInTheDocument();
  expect(screen.getByRole("heading", { name: /Pipeline/ })).toBeInTheDocument();
  expect(screen.getByRole("region", { name: "Summary" })).toBeInTheDocument();
});
