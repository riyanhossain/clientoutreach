import { describe, expect, it } from "vitest";
import {
  currentMonday,
  formatWeekLabel,
  groupPosts,
  isLocked,
  isMonday,
  postIDPath,
  safePublishedURL,
  type Post,
} from "./posts-model";

const post = (overrides: Partial<Post>): Post => ({
  id: 1,
  week_of: "2026-12-07",
  body: "A sample post.",
  status: "draft",
  scheduled_at: "2026-12-08T13:00:00Z",
  missing: [],
  problems: [],
  lengths: [{ network: "bluesky", count: 14, limit: 300, over: false }],
  width_percent: 5,
  over_limit: false,
  targets: [{ id: 1, network: "bluesky", status: "waiting", updated_at: "2026-12-07T09:00:00Z" }],
  ...overrides,
});

describe("post sections", () => {
  it("counts drafts, approved posts with active targets, and completed decisions separately", () => {
    const sections = groupPosts([
      post({ id: 1 }),
      post({ id: 2, status: "approved" }),
      post({ id: 3, status: "approved", targets: [{ id: 3, network: "mastodon", status: "published", updated_at: "" }] }),
      post({ id: 4, status: "rejected" }),
      post({ id: 5, status: "approved", targets: [{ id: 5, network: "bluesky", status: "handed_over", updated_at: "" }] }),
    ]);

    expect(sections.waiting.map(({ id }) => id)).toEqual([1]);
    expect(sections.upcoming.map(({ id }) => id)).toEqual([2, 5]);
    expect(sections.past.map(({ id }) => id)).toEqual([3, 4]);
  });

  it("locks a post after any target leaves waiting", () => {
    expect(isLocked(post({ targets: [{ id: 1, network: "bluesky", status: "waiting", updated_at: "" }] }))).toBe(false);
    expect(isLocked(post({ targets: [{ id: 1, network: "bluesky", status: "handed_over", updated_at: "" }] }))).toBe(true);
  });
});

describe("post dates and links", () => {
  it("formats and validates Monday-based weeks and selects the current Monday", () => {
    expect(formatWeekLabel("2026-12-07")).toBe("Mon 7 Dec");
    expect(isMonday("2026-12-07")).toBe(true);
    expect(isMonday("2026-12-08")).toBe(false);
    expect(currentMonday(new Date(2026, 11, 9))).toBe("2026-12-07");
  });

  it("only creates API path IDs from positive whole numbers", () => {
    expect(postIDPath(42)).toBe("42");
    expect(() => postIDPath(1.5)).toThrow(RangeError);
    expect(() => postIDPath(Number.MAX_SAFE_INTEGER + 1)).toThrow(RangeError);
    expect(() => postIDPath(0)).toThrow(RangeError);
  });

  it("only exposes published http and https links", () => {
    expect(safePublishedURL("https://posts.example/item")).toBe("https://posts.example/item");
    expect(safePublishedURL("javascript:alert(1)")).toBeNull();
    expect(safePublishedURL("/relative/path")).toBeNull();
  });
});
