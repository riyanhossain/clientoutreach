import { expect, test } from "vitest";
import { dayLabels, finding, memory, processor, type AgentRow } from "./figures";

test("day labels name the month on the first day and on the 1st, and end with Today", () => {
  const days = ["2026-11-27", "2026-11-28", "2026-11-29", "2026-11-30", "2026-12-01", "2026-12-02", "2026-12-03"];
  expect(dayLabels(days)).toEqual(["27 Nov", "28", "29", "30", "1 Dec", "2", "Today"]);
});

test.each([
  [312 * 2 ** 20, "312 MB"],
  [1075 * 2 ** 20, "1.05 GB"],
  [0, "0 MB"],
])("memory(%d) is %s", (bytes, want) => expect(memory(bytes)).toBe(want));

test("processor shows tenths of a percent", () => expect(processor(88)).toBe("8.8%"));

const row = (needs_you: number) => ({ needs_you }) as AgentRow;

test.each([
  [0, [row(0)], "Nothing is waiting on you."],
  [1, [row(1), row(0)], "1 item waits on you across 1 agent."],
  [34, [row(14), row(12), row(0), row(7)], "34 items wait on you across 3 agents."],
  [1, [row(0)], "1 item waits on you."],
])("finding with %d items", (total, agents, want) => expect(finding(total, agents)).toBe(want));
