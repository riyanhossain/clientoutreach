import { render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { Aside } from "./Aside";
import type { Item } from "./items";

const label = "Email 1 is built on this";

const item = (v: Partial<Item>): Item =>
  ({
    kind: "sequence",
    scored: false,
    checked: true,
    today: 0,
    messages: [],
    findings: [
      { code: "no_https", label: "No HTTPS", detail: "Served over http" },
      { code: "slow", label: "Slow to load", detail: "Loads in 6 s" },
    ],
    quotes: [
      { quote: "Book your appointment online.", page_url: "https://brightside.example.com/book", bears_on: "need" },
      { quote: "Open on Saturdays.", page_url: "https://brightside.example.com/about", bears_on: "what" },
    ],
    ...v,
  }) as Item;

test("the quote email 1 is built on carries the label, and nothing else does", () => {
  const v = item({});
  v.quotes[1].built_on = true;
  render(<Aside agent="ag_7k2m4x4qpz3c" v={v} />);
  const marks = screen.getAllByText(label);
  expect(marks).toHaveLength(1);
  expect(marks[0].parentElement).toHaveTextContent("Open on Saturdays.");
  expect(marks[0].parentElement).toHaveClass("bg-accent-tint");
});

test("the finding email 1 is built on carries the label", () => {
  const v = item({});
  v.findings[1].built_on = true;
  render(<Aside agent="ag_7k2m4x4qpz3c" v={v} />);
  const marks = screen.getAllByText(label);
  expect(marks).toHaveLength(1);
  expect(marks[0].closest(".bg-accent-tint")).toHaveTextContent("Slow to load");
});

test("an older draft with no built_on marks nothing", () => {
  render(<Aside agent="ag_7k2m4x4qpz3c" v={item({})} />);
  expect(screen.queryByText(label)).toBeNull();
  expect(document.querySelector(".bg-accent-tint")).toBeNull();
});
