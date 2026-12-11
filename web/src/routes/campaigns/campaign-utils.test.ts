import { describe, expect, it } from "vitest";
import { formatMoney, positiveNote, statusLabel } from "./campaign-utils";

describe("campaign formatting", () => {
  it("formats model cost and positive counts", () => {
    expect(formatMoney(0)).toBe("$0.00");
    expect(formatMoney(1_500_000)).toBe("$1.50");
    expect(positiveNote(0)).toBe("0 positive yet");
    expect(positiveNote(3)).toBe("3 positive");
  });

  it("uses the owner-facing status labels", () => {
    expect(statusLabel("active")).toBe("Active");
    expect(statusLabel("paused")).toBe("Paused");
    expect(statusLabel("draft")).toBe("Draft");
  });
});
