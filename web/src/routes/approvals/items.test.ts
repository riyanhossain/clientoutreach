import { render, screen } from "@testing-library/react";
import { createElement } from "react";
import { expect, test } from "vitest";
import { Email } from "./Email";
import { approveLabel, type Item, type Message, plan, type Queue, sequenceLine, summary, tabDate } from "./items";

const queue = (counts: Partial<Queue["counts"]>, total: number): Queue => ({
  total,
  oldest_wait: "3 h 10 m",
  counts: { all: total, reply: 0, spot: 0, sequence: 0, social: 0, ...counts },
  groups: [],
});

test("the summary counts each kind, singular or plural, joined with and", () => {
  expect(summary(queue({ reply: 2, spot: 1, sequence: 1 }, 4))).toBe(
    "4 to decide: 2 replies, 1 spot check and 1 new sequence. The oldest has waited 3 h 10 m.",
  );
  expect(summary(queue({ sequence: 3 }, 3))).toBe("3 to decide: 3 new sequences. The oldest has waited 3 h 10 m.");
});

test("an empty queue says nothing waits", () => {
  expect(summary(queue({}, 0))).toBe("Nothing to decide. New drafts appear here before anything is sent.");
});

const msg = (m: Partial<Message>): Message => ({
  id: 1,
  heading: "Step 1",
  day: 0,
  subject: "",
  body: "",
  same_footer: false,
  words: 0,
  locked: false,
  read_only: false,
  sent: false,
  threaded: false,
  problems: [],
  ...m,
});

test.each([
  [{ planned: "Today, Mon 16 Nov" }, "today"],
  [{ planned: "Day 4, Fri 20 Nov", day: 4 }, "Fri 20 Nov"],
  [{ planned: "Sent today at 11:42", sent: true }, "sent"],
  [{}, ""],
])("the tab of %o reads %s", (m, want) => expect(tabDate(msg(m))).toBe(want));

test("the plan puts each email on its day, sent ones filled, over the last day", () => {
  const item = {
    today: 2,
    messages: [
      msg({ day: 0, sent: true, planned: "Sent Sat 14 Nov at 09:00" }),
      msg({ day: 4, planned: "Day 4, Wed 18 Nov" }),
      msg({ day: 10, planned: "Day 10, Tue 24 Nov" }),
    ],
  } as Item;
  const p = plan(item);
  expect(p.days).toBe(10);
  expect(p.note).toBe("3 emails over 10 days");
  expect(p.steps.map((s) => [s.day, s.kind, s.tag])).toEqual([
    [0, "sent", "Sent"],
    [4, "planned", "Day 4"],
    [10, "planned", "Day 10"],
  ]);
  expect(p.steps[1].label).toBe("Email 2, Day 4, Wed 18 Nov");
});

test("a reply's single answer is one email, not a span of days", () => {
  const p = plan({ today: 0, messages: [msg({})] } as Item);
  expect(p.note).toBe("1 email");
  expect(p.days).toBe(1);
});

const sequence = (...days: number[]) =>
  ({ kind: "sequence", messages: days.map((day, i) => msg({ id: i + 1, day })) }) as Item;

test("a three-step sequence's button and line say when each email goes", () => {
  const v = sequence(0, 4, 10);
  expect(approveLabel(v)).toBe("Approve all 3 emails");
  expect(sequenceLine(v)).toBe(
    "Email 1 goes at the next free time, email 2 on day 4 and email 3 on day 10, unless they reply or ask to stop.",
  );
});

test("a one-step sequence's button and line name its one email", () => {
  const v = sequence(0);
  expect(approveLabel(v)).toBe("Approve 1 email");
  expect(sequenceLine(v)).toBe("Email 1 goes at the next free time, unless they reply or ask to stop.");
});

test("other kinds keep their own button", () => {
  expect(approveLabel({ kind: "reply", messages: [msg({})] } as Item)).toBe("Approve reply");
  expect(approveLabel({ kind: "spot", messages: [msg({})] } as Item)).toBe("Looks right");
});

const editing = (m: Message) =>
  render(createElement(Email, { m, editing: true, saving: false, saved: false, onSave: () => {}, onCancel: () => {} }));

test("a threaded email shows its reply subject and the line, with no subject field while editing", () => {
  editing(msg({ heading: "Step 2", subject: "Re: Your booking page", threaded: true }));
  expect(screen.getByText("Re: Your booking page")).toBeInTheDocument();
  expect(screen.getByText("Sent as a reply in email 1's thread")).toBeInTheDocument();
  expect(screen.queryByLabelText("Subject of Step 2")).toBeNull();
  expect(screen.getByLabelText("Body of Step 2")).toBeInTheDocument();
});

test("email 1 keeps its subject field while editing", () => {
  editing(msg({ heading: "Step 1", subject: "Your booking page" }));
  expect(screen.getByLabelText("Subject of Step 1")).toHaveValue("Your booking page");
  expect(screen.queryByText("Sent as a reply in email 1's thread")).toBeNull();
});
