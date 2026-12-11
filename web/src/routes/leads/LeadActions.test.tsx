import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, describe, expect, test, vi } from "vitest";
import { replyStart } from "./format";
import { Lead } from "./Lead";
import type { VerdictFields } from "./LeadVerdict";
import type { LeadDetail } from "./types";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const leadPath = `/api/agents/${agentID}/leads/7`;

const reply = {
  id: 2,
  direction: "in" as const,
  channel: "email",
  step_no: 0,
  from: "dana@harbourdental.example",
  to: "outreach@example.com",
  subject: "Re: Booking from a phone",
  body: "Could we do a quick call on Friday morning?",
  at: "2026-12-10T11:04:00Z",
  class: "interested",
  class_label: "Interested",
};

function detail(answer: LeadDetail["answer"], stage = "replied"): LeadDetail & VerdictFields {
  return {
    lead: {
      id: 7,
      name: "Harbour Dental Studio",
      place: "harbourdental.example, Austin, US",
      website: "",
      segment: "A",
      source: "test",
      stage,
      stage_label: "Replied",
      score: null,
      score_reason: "",
    },
    stages: [],
    conversation: [reply],
    answer,
    timeline: [],
    strip: null,
    checked: false,
    findings: [],
    quotes: [],
    evidence_from: "",
    contacts: [{ label: "Email", value: "info@harbourdental.example", note: "" }],
    signals: [],
    signal_network: "",
    signal_rules: [],
    verification: null,
    contact: { contactable: true, reason: "", sentence: "" },
  };
}

const drafted = { item_id: 41, message_id: 9, subject: "Re: Booking from a phone", body: "Friday at 9:30 works.", since: "2026-12-10T11:05:00Z" };

function open(data: LeadDetail & VerdictFields) {
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === leadPath && !init?.method) return json(data);
    if (path === `${leadPath}/stop`) return json({ stage: "do_not_contact" });
    if (path === `${leadPath}/reply`) return json({ item_id: 42 });
    throw new Error(`Unexpected request: ${path} ${init?.method ?? "GET"}`);
  });
  vi.stubGlobal("fetch", fetch);
  const router = createMemoryRouter([{ path: "/agents/:agent/leads/:lead", element: <Lead /> }], {
    initialEntries: [`/agents/${agentID}/leads/7`],
  });
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <RouterProvider router={router} />
    </QueryClientProvider>,
  );
  return { fetch, user: userEvent.setup() };
}

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
}

function posts(fetch: ReturnType<typeof vi.fn>) {
  return fetch.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === "POST");
}

test("Stop contact asks first, naming the lead and the address, and stops only when confirmed", async () => {
  const { fetch, user } = open(detail(null));

  await user.click(await screen.findByRole("button", { name: "Stop contact" }));
  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Stop all contact with Harbour Dental Studio?");
  expect(dialog).toHaveTextContent("info@harbourdental.example");
  expect(dialog).toHaveTextContent("can't be undone");

  await user.click(within(dialog).getByRole("button", { name: "Keep in contact" }));
  expect(posts(fetch)).toHaveLength(0);

  await user.click(screen.getByRole("button", { name: "Stop contact" }));
  await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Stop contact" }));
  await waitFor(() => expect(posts(fetch).map(([p]) => p)).toEqual([`${leadPath}/stop`]));
});

test("a stopped lead offers neither Stop contact nor Write my own", async () => {
  open(detail(null, "do_not_contact"));

  await screen.findByText("Could we do a quick call on Friday morning?");
  expect(screen.queryByRole("button", { name: "Stop contact" })).toBeNull();
  expect(screen.queryByRole("button", { name: "Write my own" })).toBeNull();
});

test("Write my own starts from the drafted answer and links to the queued item in Approvals", async () => {
  const { fetch, user } = open(detail(drafted));

  await user.click(await screen.findByRole("button", { name: "Write my own" }));
  const form = screen.getByRole("form", { name: "Your own answer" });
  expect(within(form).getByLabelText("Your answer")).toHaveValue("Friday at 9:30 works.");
  expect(screen.queryByRole("button", { name: "Approve and send" })).toBeNull();

  await user.clear(within(form).getByLabelText("Your answer"));
  await user.type(within(form).getByLabelText("Your answer"), "Friday at 10 suits me better.");
  await user.click(within(form).getByRole("button", { name: "Queue for approval" }));

  const link = await screen.findByRole("link", { name: "Open it in Approvals" });
  expect(link).toHaveAttribute("href", `/agents/${agentID}/approvals?item=42`);
  const [[path, init]] = posts(fetch);
  expect(path).toBe(`${leadPath}/reply`);
  expect(JSON.parse(String((init as RequestInit).body))).toEqual({
    subject: "Re: Booking from a phone",
    body: "Friday at 10 suits me better.",
  });
});

describe("replyStart", () => {
  test("is the drafted answer when one waits", () => {
    expect(replyStart(detail(drafted))).toEqual({ subject: drafted.subject, body: drafted.body });
  });
  test("answers the last email, adding Re: only once, when no answer waits", () => {
    expect(replyStart(detail(null))).toEqual({ subject: "Re: Booking from a phone", body: "" });
    const fresh = detail(null);
    fresh.conversation = [{ ...reply, subject: "Pricing" }];
    expect(replyStart(fresh)).toEqual({ subject: "Re: Pricing", body: "" });
  });
  test("is null with nothing to answer, or once contact has stopped", () => {
    const quiet = detail(null);
    quiet.conversation = [{ ...reply, direction: "out" }];
    expect(replyStart(quiet)).toBeNull();
    expect(replyStart(detail(drafted, "do_not_contact"))).toBeNull();
  });
});
