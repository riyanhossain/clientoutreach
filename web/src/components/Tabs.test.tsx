import { render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { Tabs } from "./Tabs";

test("a tab with an error carries a marker that a screen reader announces", () => {
  render(<Tabs label="Campaign" current="a" items={[{ id: "a", label: "Sequence" }, { id: "b", label: "Angles", error: true }]} />);
  expect(screen.getByRole("tab", { name: "Angles has an error" })).toBeInTheDocument();
  expect(screen.getByRole("tab", { name: "Sequence" })).toBeInTheDocument();
});

test("a count can be a word as well as a number", () => {
  render(<Tabs label="Lead" current="a" items={[{ id: "a", label: "Emails", count: 2 }, { id: "b", label: "Sent", count: "Dec 24" }]} />);
  expect(screen.getByText("Dec 24")).toBeInTheDocument();
});
