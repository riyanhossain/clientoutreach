import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router";
import { afterEach, expect, test, vi } from "vitest";
import { AppShell } from "./AppShell";

afterEach(() => vi.unstubAllGlobals());

// One answer that fits every route the shell reads: the agents, the account and the needs list.
const body = '{"agents":[],"email":"owner@example.com","needs":[]}';

test("the drawer closes when the page changes and on Escape", async () => {
  vi.stubGlobal("fetch", vi.fn(async () => new Response(body, { status: 200 })));
  const user = userEvent.setup();
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={["/"]}>
        <Routes>
          <Route element={<AppShell />}>
            <Route index element={<p>Home</p>} />
            <Route path="needs" element={<p>Needs page</p>} />
          </Route>
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  );
  const menu = screen.getByRole("button", { name: "Open menu" });

  await user.click(menu);
  expect(menu).toHaveAttribute("aria-expanded", "true");
  await user.click(screen.getByRole("link", { name: "Needs you" }));
  expect(await screen.findByText("Needs page")).toBeInTheDocument();
  expect(menu).toHaveAttribute("aria-expanded", "false");

  await user.click(menu);
  expect(menu).toHaveAttribute("aria-expanded", "true");
  await user.keyboard("{Escape}");
  expect(menu).toHaveAttribute("aria-expanded", "false");
});
