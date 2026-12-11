import { expect, test } from "vitest";
import { savedLabel } from "./secret";

// Local times, so the test reads the same in any timezone.
const now = new Date(2026, 11, 10, 14, 5);

test("a secret that is not kept says so", () => {
  expect(savedLabel("Key", { set: false }, now)).toBe("Not set");
});

test("a secret kept today shows the time it was added", () => {
  expect(savedLabel("Key", { set: true, updated_at: new Date(2026, 11, 10, 11, 38).toISOString() }, now)).toBe(
    "Key saved · added 11:38",
  );
  expect(savedLabel("Password", { set: true, updated_at: new Date(2026, 11, 10, 9, 4).toISOString() }, now)).toBe(
    "Password saved · added 09:04",
  );
});

test("a secret kept on another day shows the date", () => {
  expect(savedLabel("Key", { set: true, updated_at: new Date(2026, 10, 17, 11, 38).toISOString() }, now)).toBe(
    "Key saved · added 17 Nov",
  );
  // yesterday late in the evening is another day, not "today"
  expect(savedLabel("Key", { set: true, updated_at: new Date(2026, 11, 9, 23, 59).toISOString() }, now)).toBe(
    "Key saved · added 9 Dec",
  );
});

test("a kept secret with no date still says it is kept", () => {
  expect(savedLabel("Key", { set: true }, now)).toBe("Key saved");
});
