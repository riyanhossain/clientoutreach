import type { Step } from "../../components/SequenceStrip";
import { count } from "../../lib/format";
import type { LeadDetail } from "./types";

type Tone = "neutral" | "positive" | "negative" | "warning";

/** stageTone is a stage's pill: green for good news, red for an end, grey for the rest. */
export function stageTone(stage: string): Tone {
  if (["positive", "call_booked", "won"].includes(stage)) return "positive";
  if (["do_not_contact", "lost"].includes(stage)) return "negative";
  return "neutral";
}

/** classTone is a reply class's pill. */
export function classTone(cls: string): Tone {
  if (cls === "interested") return "positive";
  if (cls === "stop" || cls === "bounce") return "negative";
  return "neutral";
}

/** contactLabels name each reason campaign.Service.Contactable gives for a lead no first email may go to. */
const contactLabels: Record<string, string> = {
  do_not_contact: "On the do-not-contact list",
  no_address: "No email address",
  unattended_address: "Only addresses no one reads",
  no_mail_server: "No mail server",
  not_checked: "Mail server not checked yet",
};

/**
 * contactNote is the Leads list's short note on why a lead cannot be contacted, and that a found lead with no
 * website waits for the owner, since it is never site-checked or scored. "" when there is nothing to say.
 */
export function contactNote(lead: {
  stage: string;
  domain: string;
  contact: { contactable: boolean; reason?: string };
}): string {
  const notes: string[] = [];
  const reason = lead.contact.reason ?? "";
  if (!lead.contact.contactable && lead.stage !== "do_not_contact" && contactLabels[reason]) {
    notes.push(contactLabels[reason]);
  }
  if (lead.stage === "found" && !lead.domain) notes.push("No website, so qualify it by hand");
  return notes.join(". ");
}

/** plural is "1 lead" or "3 leads", with separators. */
export const plural = (n: number, one: string, many: string) => `${count(n)} ${n === 1 ? one : many}`;

/** pageRange is the leads shown on this page out of every match: "51 to 100 of 132". */
export function pageRange(page: number, perPage: number, shown: number, total: number): string {
  if (shown === 0) return "";
  const first = (page - 1) * perPage + 1;
  return `${count(first)} to ${count(first + shown - 1)} of ${count(total)}`;
}

const day = new Intl.DateTimeFormat("en-GB", {
  weekday: "short",
  day: "numeric",
  month: "short",
});

/** shortDate is a day as the strip names it: "Mon 30 Nov". */
export const shortDate = (at: string | Date) => day.format(new Date(at));

/** A strip as GET .../leads/{lid} answers it. */
export interface StripData {
  start: string;
  days: number;
  today: number | null;
  steps: { day: number; kind: Step["kind"]; step_no: number; at: string }[];
}

/**
 * stripSteps names each mark for screen readers ("Email 2 cancelled, was planned for Mon 14 Dec") and
 * tags the first and last marks and a reply with their day, as the mockup does.
 */
export function stripSteps(strip: StripData): Step[] {
  const last = strip.steps.length - 1;
  return strip.steps.map((s, i) => {
    const date = shortDate(s.at);
    let label: string;
    if (s.kind === "reply") label = `Reply, ${date}`;
    else if (s.kind === "cancelled") label = `Email ${s.step_no} cancelled, was planned for ${date}`;
    else if (s.kind === "planned") label = `Email ${s.step_no} planned for ${date}`;
    else label = `Email ${s.step_no} sent, ${date}`;
    const tagged = i === 0 || i === last || s.kind === "reply";
    return { day: s.day, kind: s.kind, label, tag: tagged ? date : undefined };
  });
}

/**
 * replyStart is what the owner's own answer starts from: the drafted answer when one waits, otherwise an empty
 * answer to the lead's last email, or null when there is no email to answer or contact has stopped.
 */
export function replyStart(data: LeadDetail): { subject: string; body: string } | null {
  if (data.lead.stage === "do_not_contact") return null;
  if (data.answer) return { subject: data.answer.subject, body: data.answer.body };
  const last = data.conversation.findLast((m) => m.direction === "in" && m.channel === "email");
  if (!last) return null;
  return {
    subject: /^re:/i.test(last.subject) ? last.subject : `Re: ${last.subject}`,
    body: "",
  };
}
