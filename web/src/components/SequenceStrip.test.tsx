import { render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { SequenceStrip } from "./SequenceStrip";

const steps = [
  { day: 0, kind: "sent", label: "Email 1 sent 1 Dec", tag: "Email 1" },
  { day: 4, kind: "reply", label: "They replied 5 Dec" },
  { day: 7, kind: "cancelled", label: "Email 2 cancelled by the reply" },
  { day: 14, kind: "planned", label: "Email 3 planned 15 Dec", tag: "Email 3" },
] as const;

// A mark carries its label as an SVG <title>, which getByTitle finds only directly under <svg>.
function mark(label: string) {
  const el = [...document.querySelectorAll("title")].find((t) => t.textContent === label)?.parentElement;
  if (!el) throw new Error(`no mark for ${label}`);
  return el;
}

test("a sent step is a filled dot", () => {
  render(<SequenceStrip days={14} steps={[...steps]} />);
  const m = mark("Email 1 sent 1 Dec");
  expect(m.tagName).toBe("circle");
  expect(m).toHaveAttribute("fill", "var(--text)");
});

test("a planned step is a hollow dot", () => {
  render(<SequenceStrip days={14} steps={[...steps]} />);
  const m = mark("Email 3 planned 15 Dec");
  expect(m.tagName).toBe("circle");
  expect(m).toHaveAttribute("fill", "var(--surface)");
  expect(m).toHaveAttribute("stroke", "var(--text)");
});

test("a reply is a diamond in the brand hue", () => {
  render(<SequenceStrip days={14} steps={[...steps]} />);
  const m = mark("They replied 5 Dec");
  expect(m.tagName).toBe("rect");
  expect(m.getAttribute("transform")).toMatch(/^rotate\(45 /);
  expect(m).toHaveAttribute("fill", "var(--chart-1)");
});

test("a cancelled step is a muted cross", () => {
  render(<SequenceStrip days={14} steps={[...steps]} />);
  const m = mark("Email 2 cancelled by the reply");
  expect(m.tagName).toBe("path");
  expect(m).toHaveAttribute("stroke", "var(--muted)");
});

test("steps sit at their day along the line, and tags under the ends are pulled in", () => {
  const { container } = render(<SequenceStrip days={14} steps={[...steps]} />);
  expect(mark("Email 1 sent 1 Dec")).toHaveAttribute("cx", "8");
  expect(mark("Email 3 planned 15 Dec")).toHaveAttribute("cx", "292");
  const tags = [...container.querySelectorAll("text")];
  expect(tags.map((t) => [t.textContent, t.getAttribute("text-anchor")])).toEqual([
    ["Email 1", "start"],
    ["Email 3", "end"],
  ]);
});

test("today is a line in the brand hue, only when given", () => {
  const { container, rerender } = render(<SequenceStrip days={14} steps={[...steps]} />);
  expect(container.querySelectorAll('line[stroke="var(--chart-1)"]')).toHaveLength(0);
  rerender(<SequenceStrip days={14} steps={[...steps]} today={7} />);
  const today = container.querySelector('line[stroke="var(--chart-1)"]');
  expect(today).toHaveAttribute("x1", "150");
});

test("the strip reads as one sentence to a screen reader", () => {
  render(<SequenceStrip days={14} steps={[...steps]} />);
  expect(screen.getByRole("img")).toHaveAccessibleName(
    "Email 1 sent 1 Dec; They replied 5 Dec; Email 2 cancelled by the reply; Email 3 planned 15 Dec",
  );
});

test("a tag too close to the one before it drops to a second line instead of overlapping", () => {
  const close = [
    { day: 0, kind: "sent", label: "Email 1 sent 1 Dec", tag: "1 Dec" },
    { day: 1, kind: "reply", label: "Reply, 2 Dec", tag: "2 Dec" },
    { day: 14, kind: "planned", label: "Email 3 planned 15 Dec", tag: "15 Dec" },
  ] as const;
  const { container } = render(<SequenceStrip days={14} steps={[...close]} />);
  const ys = [...container.querySelectorAll("text")].map((t) => Number(t.getAttribute("y")));
  expect(ys[1]).toBeGreaterThan(ys[0]);
  expect(ys[2]).toBe(ys[0]);
  expect(container.querySelector("svg")).toHaveAttribute("viewBox", "0 0 300 56");
});

test("tags far apart share one line and the strip keeps its height", () => {
  const { container } = render(<SequenceStrip days={14} steps={[...steps]} />);
  const ys = new Set([...container.querySelectorAll("text")].map((t) => t.getAttribute("y")));
  expect(ys.size).toBe(1);
  expect(container.querySelector("svg")).toHaveAttribute("viewBox", "0 0 300 44");
});
