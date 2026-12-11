import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { AgentOverview } from "./AgentOverview";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";

function open(initialState: "running" | "paused") {
  let state = initialState;
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === "/api/agents") {
      return json({ agents: [{ id: agentID, name: "Example agent", goal: "book_calls", state, created_at: "" }] });
    }
    if (path === `/api/agents/${agentID}/overview`) return json(overview);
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
  ],
  channels: [],
  needs: [],
  spend: { today_micros: 0, budget_micros: 0, period_micros: 0 },
  flights: [],
  strip_days: 14,
};

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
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
