import { expect, test } from "vitest";
import { doneCount, modelOf, modelsFor, stepParam, stepPath } from "./steps";

const jobs = [
  { label: "For sorting and scoring", note: "", tasks: ["score", "classify", "extract"] },
  { label: "For planning and writing", note: "", tasks: ["draft", "reply", "review", "plan"] },
];

test("a step's address names the agent once it exists", () => {
  expect(stepPath(null, 2)).toBe("/welcome/2");
  expect(stepPath("ag_7k2m4x4qpz3c", 4)).toBe("/agents/ag_7k2m4x4qpz3c/welcome/4");
});

test("only a whole number from the address is a step", () => {
  expect(stepParam("3")).toBe(3);
  expect(stepParam(undefined)).toBe(0);
  expect(stepParam("..%2F..%2Fagents")).toBe(0);
  expect(stepParam("3?x")).toBe(0);
  expect(stepParam("-1")).toBe(0);
});

test("the count of done steps ignores the current one", () => {
  const step = (n: number, done: boolean, now = false) => ({ n, title: "", done, now });
  expect(doneCount([step(1, true), step(2, true), step(3, false, true), step(4, false), step(5, false)])).toBe(2);
});

test("each job's model goes to every task of that job, trimmed", () => {
  expect(modelsFor(jobs, [" example/small ", "example/large"])).toEqual({
    score: "example/small",
    classify: "example/small",
    extract: "example/small",
    draft: "example/large",
    reply: "example/large",
    review: "example/large",
    plan: "example/large",
  });
});

test("a job's field shows the model its first task uses", () => {
  expect(modelOf(jobs[1], { score: "example/small", draft: "example/large" })).toBe("example/large");
  expect(modelOf(jobs[0], undefined)).toBe("");
});
