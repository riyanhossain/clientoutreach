import { expect, test } from "vitest";
import { canTurnOnEmail, emailHeadline, emailPill, plural } from "./headline";
import type { ChannelsView, EmailChannel } from "./types";

function view(email: Partial<EmailChannel>, more: Partial<ChannelsView> = {}): ChannelsView {
  return {
    email: { status: "disabled", reason: "", last_success: "Never", first_sent: 0, first_cap: 0, ramp: "", today: [], ...email },
    unresolved: [],
    browser_channels: [],
    show_social: false,
    networks: [],
    posts_today: 0,
    days: [],
    bounces: [],
    stops: [],
    bounce_total: 0,
    stop_total: 0,
    ...more,
  };
}

const bluesky = { network: "bluesky", label: "Bluesky", pill: "Working", tone: "positive", note: "", sent: 1, cap: 2, can_resume: false, action_label: "" } as const;

test("working email counts first contacts, and posts only when a network is chosen", () => {
  expect(emailHeadline(view({ status: "ok", first_sent: 9, first_cap: 14 })).rest).toBe("9 of 14 first contacts sent today.");
  expect(emailHeadline(view({ status: "ok", first_sent: 9, first_cap: 14 }, { networks: [bluesky], posts_today: 1 })).rest).toBe(
    "9 of 14 first contacts sent today and 1 social post handed over.",
  );
  expect(emailHeadline(view({ status: "ok" }, { networks: [bluesky], posts_today: 3 })).rest).toContain("3 social posts");
});

test("a stopped email says why", () => {
  const v = view({ status: "stopped", reason: "Too many bounces today" });
  expect(emailHeadline(v)).toEqual({ lead: "Email is stopped.", rest: "Too many bounces today" });
  expect(emailPill(v)).toEqual(["Stopped", "negative"]);
});

test("Turn on email is offered only when email is off and the test just passed", () => {
  const off = view({ status: "disabled" });
  expect(canTurnOnEmail(off)).toBe(false);
  expect(canTurnOnEmail(off, { ok: false, lines: ["The connection failed: refused"] })).toBe(false);
  expect(canTurnOnEmail(off, { ok: true })).toBe(true);
  expect(canTurnOnEmail(view({ status: "stopped" }), { ok: true })).toBe(false);
  expect(emailHeadline(off).lead).toBe("Email is not set up.");
  expect(emailHeadline(off, { ok: true }).lead).toBe("Email is off.");
  expect(emailPill(off, { ok: true })).toEqual(["Off", "neutral"]);
});

test("plural fits the noun to the count", () => {
  expect(plural(1, "send", "sends")).toBe("1 send");
  expect(plural(2, "send", "sends")).toBe("2 sends");
  expect(plural(1200, "send", "sends")).toBe("1,200 sends");
});
