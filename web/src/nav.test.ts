import { expect, test } from "vitest";
import { agentOf, nav, scopePath } from "./nav";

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

const groupsOf = (entries: { label: string; group?: string }[]) => entries.map((e) => [e.label, e.group]);

test("the agent's entries fall under Outreach, Setup, Improve and Agent in nav's order", () => {
  expect(groupsOf(nav.agent)).toEqual([
    ["Overview", undefined],
    ["Approvals", "Outreach"],
    ["Inbox", "Outreach"],
    ["Leads", "Outreach"],
    ["Campaigns", "Outreach"],
    ["Posts", "Outreach"],
    ["Channels", "Setup"],
    ["Brief", "Setup"],
    ["Strategy", "Setup"],
    ["Experiments", "Improve"],
    ["Quality", "Improve"],
    ["Suggestions", "Improve"],
    ["Costs", "Agent"],
    ["System", "Agent"],
    ["Settings", "Agent"],
  ]);
});

test("the install's entries fall under Install after Overview and Needs you", () => {
  expect(groupsOf(nav.all)).toEqual([
    ["Overview", undefined],
    ["Needs you", undefined],
    ["Agents", "Install"],
    ["Browsers", "Install"],
    ["Publishing", "Install"],
    ["Resources", "Install"],
    ["Account", "Install"],
  ]);
});
