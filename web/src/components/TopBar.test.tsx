import { expect, test } from "vitest";
import { crumbsOf } from "./TopBar";

const agent = "ag_7k2m4x4qpz3c";
const scope = { label: "Clinic sites", to: `/agents/${agent}` };

test("an agent's screen is crumbed as the agent's name, then its section", () => {
  expect(crumbsOf(`/agents/${agent}/inbox`, "Clinic sites")).toEqual([scope, { label: "Inbox" }]);
  expect(crumbsOf(`/agents/${agent}`, "Clinic sites")).toEqual([scope, { label: "Overview" }]);
  expect(crumbsOf("/needs", "")).toEqual([{ label: "All agents", to: "/" }, { label: "Needs you" }]);
});

test("a deeper page links its section", () => {
  expect(crumbsOf(`/agents/${agent}/leads/42`, "Clinic sites")).toEqual([
    scope,
    { label: "Leads", to: `/agents/${agent}/leads` },
  ]);
  expect(crumbsOf("/agents/new", "")).toEqual([{ label: "All agents", to: "/" }, { label: "Agents", to: "/agents" }]);
});

test("a path with no nav entry is crumbed by its scope alone", () => {
  expect(crumbsOf(`/agents/${agent}/connections`, "Clinic sites")).toEqual([scope]);
  expect(crumbsOf("/welcome", "")).toEqual([{ label: "All agents", to: "/" }]);
});
