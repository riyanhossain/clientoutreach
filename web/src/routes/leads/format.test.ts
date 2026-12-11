import { describe, expect, it } from "vitest";
import { pageRange, plural, stageTone, stripSteps } from "./format";

describe("pageRange", () => {
  it("counts from the page's first lead to its last, out of every match", () => {
    expect(pageRange(1, 50, 50, 132)).toBe("1 to 50 of 132");
    expect(pageRange(3, 50, 32, 132)).toBe("101 to 132 of 132");
    expect(pageRange(1, 50, 0, 0)).toBe("");
  });
});

describe("plural", () => {
  it("uses the singular for one only, with separators", () => {
    expect(plural(1, "lead", "leads")).toBe("1 lead");
    expect(plural(0, "reply", "replies")).toBe("0 replies");
    expect(plural(1234, "lead", "leads")).toBe("1,234 leads");
  });
});

describe("stageTone", () => {
  it("is green for good news, red for an end, neutral otherwise", () => {
    expect(stageTone("won")).toBe("positive");
    expect(stageTone("do_not_contact")).toBe("negative");
    expect(stageTone("contacted")).toBe("neutral");
  });
});

describe("stripSteps", () => {
  it("names every mark and tags the ends and the reply", () => {
    const steps = stripSteps({
      start: "2026-11-30T12:00:00Z",
      days: 21,
      today: 10,
      steps: [
        { day: 0, kind: "sent", step_no: 1, at: "2026-11-30T12:00:00Z" },
        { day: 10, kind: "reply", step_no: 0, at: "2026-12-10T12:00:00Z" },
        { day: 14, kind: "cancelled", step_no: 2, at: "2026-12-14T12:00:00Z" },
        { day: 21, kind: "cancelled", step_no: 3, at: "2026-12-21T12:00:00Z" },
      ],
    });
    expect(steps.map((s) => s.label)).toEqual([
      "Email 1 sent, Mon 30 Nov",
      "Reply, Thu 10 Dec",
      "Email 2 cancelled, was planned for Mon 14 Dec",
      "Email 3 cancelled, was planned for Mon 21 Dec",
    ]);
    expect(steps.map((s) => s.tag)).toEqual(["Mon 30 Nov", "Thu 10 Dec", undefined, "Mon 21 Dec"]);
  });
});
