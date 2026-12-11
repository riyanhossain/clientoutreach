import { count } from "../../lib/format";
import type { ChannelsView, TestResult, Tone } from "./types";

/** plural is n with the noun that fits it: "1 send", "2 sends". */
export const plural = (n: number, one: string, many: string) => `${count(n)} ${n === 1 ? one : many}`;

/**
 * canTurnOnEmail: email is off and the Test connection just run passed. The
 * server still refuses a resume unless the mailbox answers.
 */
export const canTurnOnEmail = (v: ChannelsView, test?: TestResult) => v.email.status === "disabled" && !!test?.ok;

/** emailHeadline is the sentence under the title: what email is doing now. */
export function emailHeadline(v: ChannelsView, test?: TestResult): { lead: string; rest: string } {
  const e = v.email;
  if (e.status === "ok") {
    const posts = v.networks.length ? ` and ${plural(v.posts_today, "social post", "social posts")} handed over` : "";
    return { lead: "Email is working.", rest: `${count(e.first_sent)} of ${count(e.first_cap)} first contacts sent today${posts}.` };
  }
  if (e.status === "stopped") return { lead: "Email is stopped.", rest: e.reason };
  if (canTurnOnEmail(v, test))
    return { lead: "Email is off.", rest: "The connection works. Turn email on when you are ready to send." };
  return { lead: "Email is not set up.", rest: "Add a mailbox on the Connections screen, then use Test connection." };
}

/** emailPill is email's status as a pill. */
export function emailPill(v: ChannelsView, test?: TestResult): [string, Tone] {
  if (v.email.status === "ok") return ["Working", "positive"];
  if (v.email.status === "stopped") return ["Stopped", "negative"];
  return [canTurnOnEmail(v, test) ? "Off" : "Not set up", "neutral"];
}
