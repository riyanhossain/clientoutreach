import { expect, test } from "vitest";
import { barWidth, conversion } from "./funnel";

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
