import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { createMemoryRouter, RouterProvider } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Lead } from "./Lead";
import type { VerdictFields } from "./LeadVerdict";
import type { LeadDetail } from "./types";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const leadPath = `/api/agents/${agentID}/leads/7`;

function detail(verification: VerdictFields["verification"], contact = contactable): LeadDetail & VerdictFields {
  return {
    lead: {
      id: 7,
      name: "Harbour Dental Studio",
      place: "harbourdental.example, Austin, US",
      website: "https://harbourdental.example/",
      segment: "A",
      source: "test",
      stage: "found",
      stage_label: "Found",
      score: 80,
      score_reason: "",
    },
    stages: [],
    conversation: [],
    answer: null,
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
    verification,
    contact,
  };
}

const contactable = { contactable: true, reason: "", sentence: "" };

function verdict(v: "verified" | "unsure" | "reject", sources: { title: string; url: string }[] = []) {
  const reasons = {
    verified: "The site is current and names Austin.",
    unsure: "The site does not name Austin.",
    reject: "The site says it has closed.",
  };
  return { verdict: v, decided_by: "agent" as const, reason: reasons[v], checked_at: "2026-12-10T10:44:00Z", sources };
}

function open(data: LeadDetail & VerdictFields) {
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const path = String(input);
    if (path === leadPath && !init?.method) return json(data);
    if (path === `${leadPath}/verdict`) return json({ verdict: "verified" });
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

// the Verification panel, found by its heading
async function section() {
  const heading = await screen.findByRole("heading", { name: "Verification" });
  return heading.closest("section") as HTMLElement;
}

test.each([
  ["verified", "Verified", [] as string[]],
  ["unsure", "To check", ["Skip it", "It's real"]],
  ["reject", "Rejected", ["It's real"]],
] as const)("a %s lead shows the pill %s, its reason and the buttons %j", async (v, pill, buttons) => {
  open(detail(verdict(v)));

  const s = await section();
  expect(within(s).getByText(pill)).toBeInTheDocument();
  expect(s).toHaveTextContent(verdict(v).reason);
  expect(within(s).queryAllByRole("button").map((b) => b.textContent)).toEqual(buttons);
});

test("It's real is the page's one primary button while the lead is unsure, and not once it was rejected", async () => {
  open(detail(verdict("unsure")));
  const real = within(await section()).getByRole("button", { name: "It's real" });
  expect(real.className).toContain("bg-primary");
  expect(document.querySelectorAll("button.bg-primary, a.bg-primary")).toHaveLength(1);
});

test("a rejected lead's It's real is not a primary button", async () => {
  open(detail(verdict("reject")));
  const real = within(await section()).getByRole("button", { name: "It's real" });
  expect(real.className).not.toContain("bg-primary");
});

test.each([
  ["It's real", "verified"],
  ["Skip it", "reject"],
] as const)("%s sends the owner's verdict %s", async (name, sent) => {
  const { fetch, user } = open(detail(verdict("unsure")));

  await user.click(within(await section()).getByRole("button", { name }));

  await waitFor(() => {
    const posts = fetch.mock.calls.filter(([, init]) => (init as RequestInit | undefined)?.method === "POST");
    expect(posts.map(([p, init]) => [p, JSON.parse(String((init as RequestInit).body))])).toEqual([
      [`${leadPath}/verdict`, { verdict: sent, note: "" }],
    ]);
  });
});

test("a web source links out in a new tab, and a javascript: address is plain text", async () => {
  open(
    detail(
      verdict("unsure", [
        { title: "Harbour Dental Studio", url: "https://harbourdental.example/" },
        { title: "<b>Listing</b>", url: "javascript:alert(1)" },
      ]),
    ),
  );
  const s = await section();

  const link = within(s).getByRole("link", { name: "Harbour Dental Studio" });
  expect(link).toHaveAttribute("href", "https://harbourdental.example/");
  expect(link).toHaveAttribute("target", "_blank");
  expect(link).toHaveAttribute("rel", "noopener noreferrer");
  expect(within(s).getAllByRole("link")).toHaveLength(1);
  expect(within(s).getByText("<b>Listing</b>")).toBeInTheDocument();
  expect(within(s).getByText("javascript:alert(1)")).toBeInTheDocument();
  expect(s.querySelector('[href^="javascript"]')).toBeNull();
});

test("a lead with no verdict yet says so and offers no decision", async () => {
  open(detail(null));
  const s = await section();
  expect(s).toHaveTextContent("Not checked yet.");
  expect(within(s).queryAllByRole("button")).toHaveLength(0);
});

test("a lead no first email may go to says why in a sentence", async () => {
  open(detail(verdict("verified"), { contactable: false, reason: "no_mail_server", sentence: "Its domain has no mail server." }));
  expect(await screen.findByText("Its domain has no mail server.")).toBeInTheDocument();
});
