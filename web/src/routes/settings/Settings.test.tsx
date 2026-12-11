import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Settings } from "./Settings";
import type { SettingsData } from "./types";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const settingsPath = `/api/agents/${agentID}/settings`;

const settings = (patch: Partial<SettingsData>): SettingsData => ({
  working_hours: { timezone: "UTC", start_hour: 9, end_hour: 17, weekdays: [1, 2, 3, 4, 5] },
  caps: [],
  email_ramp: { start_per_day: 5, end_per_day: 20, days: 21 },
  llm_daily_budget_micros: 1_000_000,
  follow_up_not_now_days: 60,
  llm_models: {},
  send_without_review: false,
  will_start: [],
  ...patch,
});

function open(data: SettingsData) {
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) !== settingsPath) throw new Error(`Unexpected request: ${String(input)}`);
    return new Response(JSON.stringify(init?.method ? { saved: true } : data), { status: 200 });
  });
  vi.stubGlobal("fetch", fetch);
  const router = createMemoryRouter([{ path: "/agents/:agent/settings", element: <Settings /> }], {
    initialEntries: [`/agents/${agentID}/settings`],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  const patches = () =>
    fetch.mock.calls
      .filter(([, init]) => (init as RequestInit | undefined)?.method === "PATCH")
      .map(([, init]) => JSON.parse(String((init as RequestInit).body)));
  return { patches, user: userEvent.setup() };
}

test("the switch is labelled and says what each position does", async () => {
  open(settings({}));

  const sw = await screen.findByRole("switch", { name: "Send without my review" });
  expect(sw).not.toBeChecked();
  expect(sw).toHaveAccessibleDescription(
    "Off: every email waits for you in Approvals. On: once a campaign has had 20 sequences in a row approved without an edit, its emails go out without waiting for you. Replies always wait for you.",
  );
});

test("turning it on lists the campaigns that will start, and saves only when the owner confirms", async () => {
  const { patches, user } = open(
    settings({ will_start: [{ id: 3, name: "Austin dentists" }, { id: 5, name: "Clinics, Dallas" }] }),
  );

  await user.click(await screen.findByRole("switch", { name: "Send without my review" }));
  const dialog = await screen.findByRole("dialog");
  expect(within(dialog).getAllByRole("listitem").map((li) => li.textContent)).toEqual(["Austin dentists", "Clinics, Dallas"]);
  await user.click(within(dialog).getByRole("button", { name: "Keep reviewing" }));
  expect(patches()).toEqual([]);

  await user.click(screen.getByRole("switch", { name: "Send without my review" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Turn on" }));
  await waitFor(() => expect(patches()).toEqual([{ send_without_review: true }]));
});

test("with no trusted campaign the dialog says nothing starts at once", async () => {
  const { user } = open(settings({}));

  await user.click(await screen.findByRole("switch", { name: "Send without my review" }));
  expect(await screen.findByRole("dialog")).toHaveTextContent("No campaign has earned trust yet");
});

test("turning it off saves at once", async () => {
  const { patches, user } = open(settings({ send_without_review: true }));

  const sw = await screen.findByRole("switch", { name: "Send without my review" });
  expect(sw).toBeChecked();
  await user.click(sw);
  await waitFor(() => expect(patches()).toEqual([{ send_without_review: false }]));
  expect(screen.queryByRole("dialog")).toBeNull();
});
