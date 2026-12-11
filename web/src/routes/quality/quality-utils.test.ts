import { describe, expect, it } from "vitest";
import { qualityRateWords, qualityTotals, type QualityCounts } from "./quality-utils";

describe("quality totals and rates", () => {
  it("groups decided, trusted, unchanged, edited and rejected counts", () => {
    const rows: QualityCounts[] = [
      { unchanged: 46, edited: 14, rejected: 4, trusted: 52 },
      { unchanged: 18, edited: 11, rejected: 6, trusted: 0 },
    ];
    expect(qualityTotals(rows)).toEqual({
      unchanged: 64,
      edited: 25,
      rejected: 10,
      trusted: 52,
      decided: 99,
    });
  });

  it("uses the owner-facing low-sample words below the display threshold", () => {
    expect(qualityRateWords({ count: 11, of: 15, words: "11 per 100" }, 20)).toBe("11 of 15: too few to say");
    expect(qualityRateWords({ count: 15, of: 20, words: "75 per 100 (likely 53 to 89)" }, 20))
      .toBe("75 per 100 (likely 53 to 89)");
  });
});
