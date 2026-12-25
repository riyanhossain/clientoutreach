import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { DraftedAnswer } from "./DraftedAnswer";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const answer = { item_id: 41, message_id: 9, subject: "Re: Booking from a phone", body: "Friday at 9:30 works.", since: "2026-12-10T11:05:00Z" };

function open() {
  const fetch = vi.fn(async () => new Response("{}", { status: 200, headers: { "Content-Type": "application/json" } }));
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  const invalidate = vi.spyOn(client, "invalidateQueries");
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <DraftedAnswer answer={answer} agent={agentID} writeButton={null} />
      </MemoryRouter>
    </QueryClientProvider>,
  );
  return { fetch, invalidate, user: userEvent.setup() };
}

test("approving the drafted answer posts to its item's approvals route", async () => {
  const { fetch, user } = open();

  expect(screen.getByText("Friday at 9:30 works.")).toBeInTheDocument();
  await user.click(screen.getByRole("button", { name: "Approve and send" }));

  await waitFor(() => expect(fetch).toHaveBeenCalledTimes(1));
  const [[path, init]] = fetch.mock.calls as unknown as [string, RequestInit][];
  expect(path).toBe(`/api/agents/${agentID}/approvals/41/approve`);
  expect(init.method).toBe("POST");
});

test("the drafted answer links its item in Approvals", () => {
  open();
  expect(screen.getByRole("link", { name: "Edit or reject in Approvals" })).toHaveAttribute(
    "href",
    `/agents/${agentID}/approvals?item=41`,
  );
});

test("approving the drafted answer refreshes the lead and the inbox list", async () => {
  const { invalidate, user } = open();

  await user.click(screen.getByRole("button", { name: "Approve and send" }));

  await waitFor(() => expect(invalidate).toHaveBeenCalledWith({ queryKey: ["inbox", agentID] }));
  expect(invalidate).toHaveBeenCalledWith({ queryKey: ["lead", agentID] });
});
