import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import type { LeadDetail } from "../leads/types";
import { Inbox } from "./Inbox";
import { chosenReply, type Reply } from "./reply";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";

function reply(id: number, leadID: number, lead: string, itemID: number): Reply {
  return {
    id,
    lead_id: leadID,
    lead,
    class: "interested",
    class_label: "Interested",
    summary: "Asks for a call next week.",
    at: "2026-12-10T10:12:00Z",
    body: "Could we talk next week?",
    item_id: itemID,
    answered: false,
    pinned: itemID > 0,
  };
}

const replies = [reply(12, 7, "Harbour Dental Care", 41), reply(9, 8, "Maple Street Physio", 0)];

function lead(id: number, name: string, answer: LeadDetail["answer"]): LeadDetail {
  return {
    lead: {
      id,
      name,
      place: "Portland, Oregon, US",
      website: "https://harbourdental.example",
      segment: "Dentists",
      source: "Map data",
      stage: "replied",
      stage_label: "Replied",
      score: 82,
      score_reason: "",
    },
    stages: [],
    conversation: [
      {
        id: id * 100,
        direction: "out",
        channel: "email",
        step_no: 1,
        from: "sam@example.com",
        to: "office@harbourdental.example",
        subject: "The booking link",
        body: "Your booking page breaks on phones.",
        at: "2026-12-08T09:00:00Z",
        class: "",
        class_label: "",
      },
      {
        id: id === 7 ? 12 : 9,
        direction: "in",
        channel: "email",
        step_no: 0,
        from: "office@harbourdental.example",
        to: "sam@example.com",
        subject: "Re: The booking link",
        body: "Could we talk next week?",
        at: "2026-12-10T10:12:00Z",
        class: "interested",
        class_label: "Interested",
      },
    ],
    answer,
    timeline: [
      { at: "2026-12-10T10:12:00Z", mark: "reply", title: "They replied", note: "", result: "", body: "", show_label: "" },
    ],
    strip: null,
    checked: true,
    findings: [],
    quotes: [],
    evidence_from: "",
    contacts: [{ label: "Email", value: "office@harbourdental.example", note: "" }],
    signals: [],
    signal_network: "",
    signal_rules: [],
  };
}

const answer = { item_id: 41, message_id: 13, subject: "Re: The booking link", body: "Friday at 9:30 works.", since: "2026-12-10T11:05:00Z" };
const leads: Record<string, LeadDetail> = {
  [`/api/agents/${agentID}/leads/7`]: lead(7, "Harbour Dental Care", answer),
  [`/api/agents/${agentID}/leads/8`]: lead(8, "Maple Street Physio", null),
};

function open(search: string) {
  const fetch = vi.fn(async (input: RequestInfo | URL) => {
    const path = String(input);
    if (path === `/api/agents/${agentID}/inbox`) {
      return json({ total: 2, waiting: 1, classes: [{ class: "interested", label: "Interested", count: 2 }], replies });
    }
    if (path === `/api/agents/${agentID}/alerts`) return json({ alerts: [] });
    if (leads[path]) return json(leads[path]);
    throw new Error(`Unexpected request: ${path}`);
  });
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={[`/agents/${agentID}/inbox${search}`]}>
        <Inbox />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { fetch };
}

function json(body: unknown) {
  return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
}

test("a reply ID from the address is used only when it is a whole number naming a listed reply", () => {
  const pick = (reply: string | null) => chosenReply(new URLSearchParams(reply === null ? "" : { reply }), replies)?.id;

  expect(pick("9")).toBe(9);
  expect(pick("12")).toBe(12);
  for (const bad of [null, "", "99", "9.0", "09", "-9", " 9", "9abc", "../9", "1e1"]) expect(pick(bad)).toBe(12);
  expect(chosenReply(new URLSearchParams("reply=9"), [])).toBeUndefined();
});

test("the thread shows the drafted answer with Approve and send when one waits", async () => {
  open("?reply=12");

  const thread = await screen.findByRole("region", { name: "Conversation" });
  expect(await within(thread).findByText("Friday at 9:30 works.")).toBeInTheDocument();
  expect(within(thread).getByRole("button", { name: "Approve and send" })).toBeInTheDocument();
  expect(within(thread).getByText("Harbour Dental Care · to sam@example.com")).toBeInTheDocument();
  expect(within(screen.getByRole("region", { name: "Replies" })).getAllByText("Answer drafted")).toHaveLength(1);
});

test("a reply with no drafted answer offers Write my own", async () => {
  const { fetch } = open("?reply=9");

  const thread = await screen.findByRole("region", { name: "Conversation" });
  expect(await within(thread).findByRole("button", { name: "Write my own" })).toBeInTheDocument();
  expect(within(thread).queryByRole("button", { name: "Approve and send" })).not.toBeInTheDocument();
  expect(fetch).not.toHaveBeenCalledWith(`/api/agents/${agentID}/leads/7`, expect.anything());
});

test("the lead pane shows the lead's contacts, stage and note box", async () => {
  open("?reply=12");

  const pane = await screen.findByRole("complementary", { name: "Lead details" });
  expect(await within(pane).findByText("office@harbourdental.example")).toBeInTheDocument();
  expect(within(pane).getByText("Replied")).toBeInTheDocument();
  expect(within(pane).getByRole("textbox", { name: "Add a note" })).toBeInTheDocument();
  expect(within(pane).getByRole("link", { name: /Open lead/ })).toHaveAttribute("href", `/agents/${agentID}/leads/7`);
});
