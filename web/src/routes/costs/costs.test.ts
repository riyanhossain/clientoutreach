import { describe, expect, it } from "vitest";
import { spendBars } from "./cost-chart";
import { costLabel, costUnknownNote } from "./cost-label";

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

describe("costLabel", () => {
  it("says cost unknown for a row with calls that carried no cost", () => {
    expect(costLabel(420_000, 0)).toBe("$0.42");
    expect(costLabel(0, 2)).toBe("cost unknown");
    expect(costLabel(420_000, 1)).toBe("$0.42 + cost unknown");
  });
});

describe("costUnknownNote", () => {
  it("says the budget cannot count calls of unknown cost", () => {
    expect(costUnknownNote(1)).toBe("1 model call came back without a cost, so the daily budget cannot count it.");
    expect(costUnknownNote(1200)).toBe(
      "1,200 model calls came back without a cost, so the daily budget cannot count them.",
    );
  });
});
