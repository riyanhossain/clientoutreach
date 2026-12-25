import { render, screen } from "@testing-library/react";
import { expect, test } from "vitest";
import { Kpis } from "./Kpis";

const fill = (meter: HTMLElement) => parseFloat((meter.firstElementChild as HTMLElement).style.width);

test("a figure with a limit draws a meter at the true ratio, at most full", () => {
  render(
    <Kpis
      label="Summary"
      items={[
        { label: "First contacts today", value: 7, of: 12, meter: { value: 7, max: 12 } },
        { label: "Model spend today", value: "$1.30", of: "$1.00", meter: { value: 130, max: 100, muted: true } },
      ]}
    />,
  );
  const [contacts, spend] = screen.getAllByRole("meter");
  expect(contacts).toHaveAccessibleName("First contacts today");
  expect(fill(contacts)).toBeCloseTo(58.33, 2);
  expect(fill(spend)).toBe(100);
});

test("a figure without icon, tone or meter shows its label, value and note", () => {
  const { container } = render(
    <Kpis label="Summary" items={[{ label: "Replies, 30 days", value: 23, note: "18% of 128 contacted" }]} />,
  );
  expect(screen.getByRole("region", { name: "Summary" })).toBeInTheDocument();
  expect(screen.getByText("Replies, 30 days")).toBeInTheDocument();
  expect(screen.getByText("23")).toBeInTheDocument();
  expect(screen.getByText("18% of 128 contacted")).toBeInTheDocument();
  expect(screen.queryByRole("meter")).not.toBeInTheDocument();
  expect(container.querySelector("svg")).toBeNull();
});
