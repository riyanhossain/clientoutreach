import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, expect, test, vi } from "vitest";
import { LeadNote } from "./LeadNote";

afterEach(() => vi.unstubAllGlobals());

const agentID = "ag_7k2m4x4qpz3c";
const notesPath = `/api/agents/${agentID}/leads/7/notes`;

function open(answer: () => Response) {
  const fetch = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    if (String(input) === notesPath && init?.method === "POST") return answer();
    throw new Error(`Unexpected request: ${String(input)} ${init?.method ?? "GET"}`);
  });
  vi.stubGlobal("fetch", fetch);
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  render(
    <QueryClientProvider client={client}>
      <LeadNote leadID={7} agent={agentID} />
    </QueryClientProvider>,
  );
  return { fetch, user: userEvent.setup() };
}

function json(status: number, body: unknown) {
  return new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } });
}

test("counts the characters left as the owner types, and says a note is kept for good", async () => {
  const { user } = open(() => json(201, {}));

  expect(screen.getByText("2,000 characters left")).toBeInTheDocument();
  await user.type(screen.getByLabelText("Add a note"), "Café call");
  expect(screen.getByText("1,991 characters left")).toBeInTheDocument();
  expect(screen.getByText("A note is kept for good. It can't be changed or removed.")).toBeInTheDocument();
});

test("a saved note clears the box", async () => {
  const { fetch, user } = open(() => json(201, {}));

  await user.type(screen.getByLabelText("Add a note"), "Called them.{enter}They asked for a price.");
  await user.click(screen.getByRole("button", { name: "Save note" }));

  await waitFor(() => expect(screen.getByLabelText("Add a note")).toHaveValue(""));
  const [[, init]] = fetch.mock.calls;
  expect(JSON.parse(String((init as RequestInit).body))).toEqual({ text: "Called them.\nThey asked for a price." });
});

test("the server's refusal is shown and the text is kept", async () => {
  const { user } = open(() =>
    json(422, { error: { code: "invalid", fields: { text: "Keep the note to 2,000 characters." } } }),
  );

  await user.type(screen.getByLabelText("Add a note"), "Too long, the server says.");
  await user.click(screen.getByRole("button", { name: "Save note" }));

  expect(await screen.findByRole("alert")).toHaveTextContent("Keep the note to 2,000 characters.");
  expect(screen.getByLabelText("Add a note")).toHaveValue("Too long, the server says.");
});
