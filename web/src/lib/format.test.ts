import { expect, test } from "vitest";
import { count, money, relativeTime, signed } from "./format";

test.each([
  [0.14, "$0.14"],
  [4.5, "$4.50"],
  [0, "$0.00"],
  [1234.567, "$1,234.57"],
])("money(%d) is %s", (v, want) => expect(money(v)).toBe(want));

test.each([
  [43, "43"],
  [12345, "12,345"],
  [1000000, "1,000,000"],
])("count(%d) is %s", (v, want) => expect(count(v)).toBe(want));

test.each([
  [2, "+2"],
  [0, "0"],
  [-1, "−1"],
  [-1500, "−1,500"],
])("signed(%d) is %s, with a true minus", (v, want) => expect(signed(v)).toBe(want));

const now = new Date("2026-12-10T11:44:00Z");
test.each([
  ["2026-12-10T11:43:40Z", "now"],
  ["2026-12-10T11:39:00Z", "5 minutes ago"],
  ["2026-12-10T08:32:00Z", "3 hours ago"],
  ["2026-12-09T09:00:00Z", "yesterday"],
  ["2026-12-06T11:44:00Z", "4 days ago"],
  ["2026-12-10T12:14:00Z", "in 30 minutes"],
])("relativeTime(%s) is %s", (at, want) => expect(relativeTime(at, now)).toBe(want));
