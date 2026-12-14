import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { AddToDoNotContact } from "./DoNotContact";

afterEach(() => vi.unstubAllGlobals());

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

function renderWith(answer: Response) {
  const fetch = vi.fn(async () => answer);
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <AddToDoNotContact />
    </QueryClientProvider>,
  );
  return fetch;
}

async function enter(text: string) {
  const user = userEvent.setup();
  await user.type(screen.getByLabelText("One email address or domain per line"), text);
  await user.click(screen.getByRole("button", { name: "Add to the do-not-contact list" }));
  return user;
}

test("the dialog names the number of lines, says entries are permanent, and sends nothing until confirmed", async () => {
  const fetch = renderWith(json({ added: 2, skipped: 0, invalid: 0 }));
  const user = await enter("client@example.com{enter}{enter}  {enter}example.org");

  const dialog = await screen.findByRole("dialog");
  expect(dialog).toHaveTextContent("Add 2 entries to the do-not-contact list?");
  expect(dialog).toHaveTextContent("No agent will ever write to them. Entries are permanent: nobody can remove one.");
  expect(fetch).not.toHaveBeenCalled();

  await user.click(screen.getByRole("button", { name: "Cancel" }));
  expect(screen.queryByRole("dialog")).toBeNull();
  expect(fetch).not.toHaveBeenCalled();
});

test("confirming sends the entries with confirm and shows the three counts", async () => {
  const fetch = renderWith(json({ added: 3, skipped: 1, invalid: 2 }));
  const user = await enter("client@example.com{enter}example.org");
  await user.click(await screen.findByRole("button", { name: "Add 2 entries" }));

  expect(fetch).toHaveBeenCalledOnce();
  const [path, init] = fetch.mock.calls[0] as unknown as [string, RequestInit];
  expect(path).toBe("/api/suppressions");
  expect(init.method).toBe("POST");
  expect(JSON.parse(String(init.body))).toEqual({ entries: "client@example.com\nexample.org", confirm: true });
  expect(await screen.findByRole("status")).toHaveTextContent(
    "3 added, 1 already on the list, 2 not an email address or domain.",
  );
});

test("a refused import shows the server's field error", async () => {
  renderWith(json({ error: { code: "invalid", fields: { entries: "Enter at most 1,000 lines at a time." } } }, 422));
  const user = await enter("client@example.com");
  await user.click(await screen.findByRole("button", { name: "Add 1 entry" }));

  expect(await screen.findByRole("alert")).toHaveTextContent("Enter at most 1,000 lines at a time.");
});
