import { expect, test } from "vitest";
import { canDelete, goalLabel } from "./agent";

test.each([
  ["Web clients, Austin", true],
  ["web clients, austin", false],
  ["Web clients, Austin ", false],
  ["Web clients", false],
  ["", false],
])("typing %j deletes 'Web clients, Austin': %s", (typed, want) => {
  expect(canDelete(typed, "Web clients, Austin")).toBe(want);
});

test("a goal is named in the owner's words, an unknown one as it is", () => {
  expect(goalLabel("get_signups")).toBe("Get signups");
  expect(goalLabel("sell_boats")).toBe("sell_boats");
});
