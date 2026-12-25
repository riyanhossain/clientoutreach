import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Leads } from "./Leads";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const filtered = "stage=qualified&country=US";

const page = {
  summary: { total: 3, qualified: 2, contacted: 1, replied: 0 },
  total: 1,
  page: 1,
  per_page: 50,
  stages: [
    { value: "found", label: "Found" },
    { value: "qualified", label: "Qualified" },
  ],
  segments: ["Dentists"],
  countries: ["CA", "US"],
  leads: [
    {
      id: 7,
      name: "Harbour Dental Studio",
      domain: "harbourdental.example",
      country: "US",
      segment: "Dentists",
      source: "Map data",
      stage: "qualified",
      stage_label: "Qualified",
      score: 82,
      updated_at: "2026-12-24T10:00:00Z",
      contact: { contactable: true },
    },
  ],
};

// open shows Leads at ?stage=qualified&country=US and answers GET .../leads only when release is called,
// so the first render has no options in the selects.
function open() {
  let release = () => {};
  const answered = new Promise<void>((resolve) => (release = resolve));
  const fetch = vi.fn(async (input: RequestInfo | URL) => {
    if (String(input) !== `/api/agents/${agentID}/leads?${filtered}`) throw new Error(`Unexpected request: ${String(input)}`);
    await answered;
    return new Response(JSON.stringify(page), { status: 200, headers: { "Content-Type": "application/json" } });
  });
  vi.stubGlobal("fetch", fetch);
  const router = createMemoryRouter([{ path: "/agents/:agent/leads", element: <Leads /> }], {
    initialEntries: [`/agents/${agentID}/leads?${filtered}`],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return release;
}

test("the Stage and Country filters show the applied filter once their options arrive", async () => {
  const release = open();
  const filter = () => within(screen.getByRole("search"));
  expect(filter().getByLabelText("Stage")).toHaveValue("");

  release();
  await screen.findByText("Harbour Dental Studio");
  await waitFor(() => expect(filter().getByLabelText("Stage")).toHaveValue("qualified"));
  expect(filter().getByLabelText("Country")).toHaveValue("US");
  expect(filter().getByLabelText("Segment")).toHaveValue("");
});

test("Download carries the applied filters", async () => {
  open()();
  expect(await screen.findByRole("link", { name: "Download" })).toHaveAttribute(
    "href",
    `/api/agents/${agentID}/leads.csv?${filtered}`,
  );
});
