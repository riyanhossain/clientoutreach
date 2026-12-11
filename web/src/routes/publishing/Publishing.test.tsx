import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router";
import { afterEach, describe, expect, it, vi } from "vitest";
import { api } from "../../api/client";
import { Publishing } from "./Publishing";

vi.mock("../../api/client", () => ({ api: vi.fn() }));

describe("Publishing", () => {
  afterEach(() => vi.clearAllMocks());

  it("does not report publishing as uninstalled when status cannot load", async () => {
    vi.mocked(api).mockRejectedValue(new Error("request failed"));
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });

    render(
      <QueryClientProvider client={client}>
        <MemoryRouter>
          <Publishing />
        </MemoryRouter>
      </QueryClientProvider>,
    );

    expect(await screen.findByRole("alert")).toHaveTextContent("Publishing status could not be loaded.");
    expect(screen.queryByRole("heading", { name: "Publishing is not installed" })).not.toBeInTheDocument();
  });
});
