import { expect, test } from "vitest";
import { barWidth, conversion, firstContacts, type AgentOverviewData } from "./funnel";

test.each([
  [9, 37, "Qualified", "24% of 37 qualified"],
  [1, 2, "Contacted", "1 of 2, too few to say"],
  [0, 19, "Found", "0 of 19, too few to say"],
  [10, 20, "Found", "50% of 20 found"],
  [1, 40, "Replied", "3% of 40 replied"],
])("conversion(%d of %d %s) is %s", (n, prev, label, want) => expect(conversion(n, prev, label)).toBe(want));

test.each([
  [5, 20, 25],
  [0, 0, 0],
  [30, 20, 100],
])("barWidth(%d of %d found) is %d%%", (n, found, want) => expect(barWidth(n, found)).toBe(want));

const channel = (name: string, first_today: number, first_cap: number): AgentOverviewData["channels"][number] => ({
  channel: name,
  contacted: 0,
  replied: 0,
  positive: 0,
  status: "ok",
  first_today,
  first_cap,
});

test("first contacts come from the email channel's first_today and first_cap", () => {
  expect(firstContacts([channel("linkedin", 3, 20), channel("email", 7, 12)])).toEqual({ today: 7, cap: 12 });
});

test("with no email channel there is no first-contacts figure", () => {
  expect(firstContacts([channel("linkedin", 3, 20)])).toBeNull();
  expect(firstContacts([])).toBeNull();
});
