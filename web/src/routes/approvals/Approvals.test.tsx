import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Approvals } from "./Approvals";
import type { Queue } from "./items";

afterEach(() => vi.unstubAllGlobals());

const agent = "ag_7k2m4x4qpz3c";

const queue = (social: number): Queue => ({
  total: 2 + social,
  oldest_wait: "3 h",
  counts: { all: 2 + social, reply: 1, sequence: 1, spot: 0, social },
  groups: [
    { kind: "reply", title: "Replies", items: [{ id: 7, name: "Harbour Dental Care", urgent: true, when: "1 h", line: "Asks for a call" }] },
    { kind: "sequence", title: "New sequences", items: [{ id: 9, name: "Cedar Grove Chiropractic", urgent: false, when: "3 h", line: "3 emails" }] },
  ],
});

// fetch answers the queue, and refuses every item so the test needs no item fixture.
function serve(q: Queue) {
  const fetch = vi.fn(async (url: string) =>
    url.includes("/approvals?")
      ? new Response(JSON.stringify(q), { status: 200 })
      : new Response(JSON.stringify({ error: { code: "not_found", message: "Not found." } }), { status: 404 }),
  );
  vi.stubGlobal("fetch", fetch);
  return fetch;
}

function show(search: string) {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={[`/agents/${agent}/approvals${search}`]}>
        <Approvals />
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

test.each([
  { social: 0, search: "", shown: false },
  { social: 1, search: "", shown: true },
  { social: 0, search: "?kind=social", shown: true },
])("the Social chip shows only when there is a social item or it is chosen ($social, $search)", async ({ social, search, shown }) => {
  serve(queue(social));
  show(search);
  expect(await screen.findByRole("link", { name: /^All/ })).toBeInTheDocument();
  expect(screen.queryByRole("link", { name: /^Social/ }) !== null).toBe(shown);
});

test.each(["1.5", "abc", "-7", "1e1"])("an item in the address that is not a whole number chooses the first row (%s)", async (item) => {
  const fetch = serve(queue(0));
  show(`?item=${item}`);
  const first = await screen.findByRole("link", { name: /Harbour Dental Care/ });
  expect(first).toHaveAttribute("aria-current", "true");
  await waitFor(() => expect(fetch).toHaveBeenCalledWith(`/api/agents/${agent}/approvals/7`, expect.anything()));
  for (const [url] of fetch.mock.calls) expect(url).not.toMatch(/approvals\/(?!7$)[^?]/);
});
