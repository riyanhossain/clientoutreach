import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { cleanup, render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Connections } from "../connections/Connections";
import { Channels } from "./Channels";
import type { ChannelsView, EmailChannel } from "./types";

afterEach(() => vi.unstubAllGlobals());

function open(path: string, body?: unknown) {
  const fetch = vi.fn(() => (body ? Promise.resolve(new Response(JSON.stringify(body))) : new Promise<Response>(() => {})));
  vi.stubGlobal("fetch", fetch);
  const router = createMemoryRouter(
    [
      { path: "agents/:agent/channels", element: <Channels /> },
      { path: "agents/:agent/connections", element: <Connections /> },
    ],
    { initialEntries: [path] },
  );
  render(
    <QueryClientProvider client={new QueryClient()}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return fetch;
}

// A decoded "../" in the agent segment would send the screen's requests to
// another API path of the same origin, with the owner's session.
test.each([
  "/agents/..%2F..%2Fauth%2Fsign-out/channels",
  "/agents/..%2Fapprovals/connections",
  "/agents/ag_short/channels",
])("an address with no valid agent ID sends no request: %s", (path) => {
  const fetch = open(path);
  expect(screen.getByText("There is no agent at this address.")).toBeInTheDocument();
  expect(fetch).not.toHaveBeenCalled();
});

test.each([
  ["/agents/ag_7k2m4x4qpz3c/channels", "/api/agents/ag_7k2m4x4qpz3c/channels"],
  ["/agents/ag_7k2m4x4qpz3c/connections", "/api/agents/ag_7k2m4x4qpz3c/connections"],
])("a valid agent ID asks only for that agent's data: %s", (path, want) => {
  const fetch = open(path);
  expect(fetch).toHaveBeenCalledWith(want, expect.anything());
});

function view(email: Partial<EmailChannel>): ChannelsView {
  return {
    email: { status: "ok", reason: "", last_success: "Today, 10:42", first_sent: 7, first_cap: 12, ramp: "", today: [], ...email },
    unresolved: [],
    browser_channels: [],
    show_social: false,
    networks: [],
    posts_today: 0,
    days: [],
    bounces: [],
    stops: [],
    bounce_total: 0,
    stop_total: 0,
  };
}

const channels = "/agents/ag_7k2m4x4qpz3c/channels";

test("first contacts today show against today's cap with a meter", async () => {
  open(channels, view({ ramp: "Ramping up: 12 of 20 per day" }));
  const meter = await screen.findByRole("meter", { name: "First contacts today" });
  expect(meter).toHaveAttribute("aria-valuenow", "7");
  expect(meter).toHaveAttribute("aria-valuemax", "12");
  const card = meter.parentElement!.parentElement!;
  expect(card).toHaveTextContent("7of 12");
  expect(card).toHaveTextContent("Ramping up: 12 of 20 per day");
});

test("the Ramping up pill shows only while the server reports a ramp", async () => {
  open(channels, view({ ramp: "Ramping up: 12 of 20 per day" }));
  expect(await screen.findByText("Ramping up")).toBeInTheDocument();
  cleanup();
  open(channels, view({ ramp: "" }));
  await screen.findByRole("meter", { name: "First contacts today" });
  expect(screen.queryByText("Ramping up")).not.toBeInTheDocument();
});
