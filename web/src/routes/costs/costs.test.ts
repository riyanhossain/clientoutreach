import { describe, expect, it } from "vitest";
import { spendBars } from "./cost-chart";

describe("spendBars", () => {
  it("scales daily bars against a rounded maximum and preserves zero-spend days", () => {
    const result = spendBars([
      { date: "2026-11-15", cost_micros: 120_000 },
      { date: "2026-11-16", cost_micros: 0 },
      { date: "2026-11-17", cost_micros: 500_000 },
    ]);

    expect(result.max).toBe(600_000);
    expect(result.bars.map(({ height }) => height)).toEqual([36, 0, 150]);
    expect(result.bars.map(({ x }) => x)).toEqual([54, 504, 954]);
  });
});
