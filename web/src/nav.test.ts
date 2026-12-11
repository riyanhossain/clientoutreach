import { expect, test } from "vitest";
import { agentOf, scopePath } from "./nav";

test.each([
  ["/", null],
  ["/agents", null],
  ["/agents/new", null],
  ["/agents/ag_7k2m4x4qpz3c", "ag_7k2m4x4qpz3c"],
  ["/agents/ag_7k2m4x4qpz3c/approvals/12", "ag_7k2m4x4qpz3c"],
])("the agent of %s is %s", (path, want) => expect(agentOf(path)).toBe(want));

test("an agent's entries live under its own path, the install's at the root", () => {
  expect(scopePath("ag_7k2m4x4qpz3c", "approvals")).toBe("/agents/ag_7k2m4x4qpz3c/approvals");
  expect(scopePath("ag_7k2m4x4qpz3c", "")).toBe("/agents/ag_7k2m4x4qpz3c");
  expect(scopePath(null, "needs")).toBe("/needs");
  expect(scopePath(null, "")).toBe("/");
});
