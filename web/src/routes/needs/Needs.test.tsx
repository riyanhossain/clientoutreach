import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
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
