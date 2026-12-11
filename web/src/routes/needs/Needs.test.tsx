import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { Needs } from "./Needs";

afterEach(() => vi.unstubAllGlobals());

// A fresh install has nothing waiting; the screen says so instead of failing.
test.each([['{"needs":[]}'], ['{"needs":null}']])("the Needs screen shows its empty state for %s", async (body) => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(body, { status: 200 })));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <Needs />
    </QueryClientProvider>,
  );
  expect(await screen.findByText("Nothing needs you right now.")).toBeInTheDocument();
  expect(screen.queryByRole("alert")).not.toBeInTheDocument();
});

test("leads to check link to each lead, with their names as text", async () => {
  const need = {
    what: "2 leads to check",
    count: 2,
    agent_id: "ag_7k2m4x4qpz3c",
    where: "Web clients, Austin",
    note: "Not sure they are real; nothing is drafted until you decide",
    action: "Check",
    href: "/agents/ag_7k2m4x4qpz3c/leads/4",
    leads: [
      { name: "Harbour Dental", href: "/agents/ag_7k2m4x4qpz3c/leads/4" },
      { name: "<i>Lakeside</i> Bakery", href: "/agents/ag_7k2m4x4qpz3c/leads/9" },
    ],
  };
  vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify({ needs: [need] }), { status: 200 })));
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <Needs />
      </MemoryRouter>
    </QueryClientProvider>,
  );

  expect(await screen.findByText("2 leads to check")).toBeInTheDocument();
  expect(screen.getByRole("link", { name: "Harbour Dental" })).toHaveAttribute("href", "/agents/ag_7k2m4x4qpz3c/leads/4");
  expect(screen.getByRole("link", { name: "<i>Lakeside</i> Bakery" })).toHaveAttribute(
    "href",
    "/agents/ag_7k2m4x4qpz3c/leads/9",
  );
});
