import { describe, expect, it } from "vitest";
import { waitingCount } from "./experiment-utils";

describe("experiment counts", () => {
  it("counts contacted leads still waiting for replies without going below zero", () => {
    expect(waitingCount(151, 138)).toBe(13);
    expect(waitingCount(8, 10)).toBe(0);
  });
});
