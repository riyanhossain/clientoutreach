import type { SecretState } from "./types";

const time = new Intl.DateTimeFormat("en-GB", { hour: "2-digit", minute: "2-digit", hourCycle: "h23" });
const date = new Intl.DateTimeFormat("en-GB", { day: "numeric", month: "short" });

/**
 * savedLabel says whether a secret is kept and when it was added, never what
 * it is: "Not set", "Key saved", "Key saved · added 11:38" today, or
 * "Key saved · added 17 Nov" on another day.
 */
export function savedLabel(noun: string, s: SecretState, now: Date): string {
  if (!s.set) return "Not set";
  if (!s.updated_at) return `${noun} saved`;
  const at = new Date(s.updated_at);
  const today = at.toDateString() === now.toDateString();
  return `${noun} saved · added ${today ? time.format(at) : date.format(at)}`;
}
