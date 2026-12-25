import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, within } from "@testing-library/react";
import { expect, test } from "vitest";
import { Mailboxes } from "./Mailboxes";
import type { MailboxRow } from "./types";

function mailbox(m: Partial<MailboxRow>): MailboxRow {
  return {
    id: 1,
    address: "sam@example.com",
    way: "Gmail or Google Workspace",
    state: "Healthy",
    tone: "positive",
    note: "0 bounces, 0 stop requests in 7 days",
    sent: 5,
    cap: 20,
    sent_note: "Warmed up",
    paused: false,
    password: { set: true, updated_at: "2026-12-03T09:00:00Z" },
    warning: "",
    ...m,
  };
}

function show(rows: MailboxRow[]) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Mailboxes agent="ag_7k2m4x4qpz3c" rows={rows} onAdd={() => {}} />
    </QueryClientProvider>,
  );
}

const card = (address: string) => within(screen.getByRole("region", { name: address }));

test("a mailbox shows Connected only when its password is kept", () => {
  show([
    mailbox({ id: 1, address: "sam@example.com" }),
    mailbox({ id: 2, address: "hello@example.com", password: { set: false } }),
  ]);
  expect(card("sam@example.com").getByText("Connected")).toBeInTheDocument();
  expect(card("hello@example.com").queryByText("Connected")).not.toBeInTheDocument();
  expect(card("hello@example.com").getByText("Not set")).toBeInTheDocument();
});

test("a paused mailbox offers Resume and not Remove", () => {
  show([
    mailbox({ id: 1, address: "sam@example.com" }),
    mailbox({ id: 2, address: "paused@example.com", paused: true, state: "Paused", tone: "negative" }),
  ]);
  expect(card("paused@example.com").getByRole("button", { name: "Resume" })).toBeInTheDocument();
  expect(card("paused@example.com").queryByRole("button", { name: /Remove/ })).not.toBeInTheDocument();
  expect(card("sam@example.com").getByRole("button", { name: "Remove sam@example.com" })).toBeInTheDocument();
  expect(card("sam@example.com").queryByRole("button", { name: "Resume" })).not.toBeInTheDocument();
});
