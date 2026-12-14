import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Alerts } from "./Alerts";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const alertsPath = `/api/agents/${agentID}/alerts`;

const alerts = [
  {
    id: 2,
    kind: "hot_lead",
    title: "<b>Brightside Physio</b> is a hot lead",
    body: "They asked for a call.",
    at: "2026-12-10T11:40:00Z",
    read: false,
    leadId: 7,
  },
  {
    id: 1,
    kind: "needs_review",
    title: "Mail at hello@example.com matched no lead",
    body: "2 messages arrived that belong to no lead.",
    at: "2026-12-10T09:00:00Z",
    read: false,
    leadId: 0,
  },
  { id: 3, kind: "needs_review", title: "Already read", body: "", at: "2026-12-09T09:00:00Z", read: true, leadId: 0 },
];

function open(list: unknown[]) {
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === alertsPath) return json(200, { alerts: list });
    if (path.startsWith(`${alertsPath}/`) && init?.method === "POST") return new Response(null, { status: 204 });
    throw new Error(`Unexpected request: ${path} ${init?.method ?? "GET"}`);
  });
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(client, "invalidateQueries");
  const view = render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/agents/${agentID}/inbox`]}>
        <Alerts agent={agentID} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { fetch, invalidate, view, user: userEvent.setup() };
}

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("unread alerts render as text, with a link to the lead when there is one", async () => {
  open(alerts);

  expect(await screen.findByText("<b>Brightside Physio</b> is a hot lead")).toBeInTheDocument();
  expect(screen.getByText("They asked for a call.")).toBeInTheDocument();
  expect(screen.getByText("Mail at hello@example.com matched no lead")).toBeInTheDocument();
  expect(screen.queryByText("Already read")).not.toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Open the lead" })).toHaveAttribute("href", `/agents/${agentID}/leads/7`);
  expect(screen.getAllByRole("link")).toHaveLength(1);
});

test("Mark read calls the route, then refetches the alerts and the needs", async () => {
  const { fetch, invalidate, user } = open(alerts);

  const [first] = await screen.findAllByRole("button", { name: "Mark read" });
  await user.click(first);

  await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ["needs"] }));
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["alerts", agentID] });
  expect(fetch).toHaveBeenCalledWith(`${alertsPath}/2/read`, expect.objectContaining({ method: "POST" }));
});

test("the panel is not shown when every alert is read", async () => {
  const { fetch, view } = open([alerts[2]]);

  await waitFor(() => expect(fetch).toHaveBeenCalled());
  expect(view.container).toBeEmptyDOMElement();
});
