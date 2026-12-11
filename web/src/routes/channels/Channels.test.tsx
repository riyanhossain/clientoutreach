import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Connections } from "../connections/Connections";
import { Channels } from "./Channels";

afterEach(() => vi.unstubAllGlobals());

function open(path: string) {
  const fetch = vi.fn(() => new Promise<Response>(() => {}));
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
