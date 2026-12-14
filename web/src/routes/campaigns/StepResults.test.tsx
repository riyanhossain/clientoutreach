import { render, screen, within } from "@testing-library/react";
import { expect, test } from "vitest";
import { type StepResult, StepResults } from "./StepResults";

const rate = (count: number, of: number, words: string) => ({ count, of, low: 0, high: 1, words });

test("the table shows the server's words for each step", () => {
  const steps: StepResult[] = [
    { step_no: 1, sent: 20, replies: rate(3, 20, "15 per 100 (likely 5 to 36)"), positive: rate(0, 20, "0 per 100 (likely 0 to 16)") },
    { step_no: 2, sent: 14, replies: rate(2, 14, "2 of 14: too few to say"), positive: rate(1, 14, "1 of 14: too few to say") },
  ];
  render(<StepResults steps={steps} />);
  const rows = screen.getAllByRole("row");
  expect(within(rows[0]).getAllByRole("columnheader").map((th) => th.textContent)).toEqual(["Step", "Sent", "Replies", "Positive"]);
  expect(within(rows[1]).getAllByRole("cell").map((td) => td.textContent)).toEqual(["Email 1", "20", "15 per 100 (likely 5 to 36)", "0 per 100 (likely 0 to 16)"]);
  expect(within(rows[2]).getAllByRole("cell").map((td) => td.textContent)).toEqual(["Email 2", "14", "2 of 14: too few to say", "1 of 14: too few to say"]);
});

test("a campaign with nothing sent says so instead of a table of zeros", () => {
  render(<StepResults steps={[
    { step_no: 1, sent: 0, replies: rate(0, 0, "0 of 0: too few to say"), positive: rate(0, 0, "0 of 0: too few to say") },
    { step_no: 2, sent: 0, replies: rate(0, 0, "0 of 0: too few to say"), positive: rate(0, 0, "0 of 0: too few to say") },
  ]} />);
  expect(screen.getByText("Nothing sent yet.")).toBeInTheDocument();
  expect(screen.queryByRole("table")).toBeNull();
});
