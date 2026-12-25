/** Reply is one reply as GET /api/agents/{id}/inbox lists it. */
export interface Reply {
  id: number;
  lead_id: number;
  lead: string;
  class: string;
  class_label: string;
  summary: string;
  at: string;
  body: string;
  item_id: number;
  answered: boolean;
  pinned: boolean;
}

/** InboxPage is GET /api/agents/{id}/inbox. */
export interface InboxPage {
  total: number;
  waiting: number;
  classes: { class: string; label: string; count: number }[];
  replies: Reply[];
}

/**
 * chosenReply is the reply ?reply= names, taken only when it is a whole number naming a listed reply, and
 * otherwise the first reply; undefined when none is listed.
 */
export function chosenReply(params: URLSearchParams, replies: Reply[]): Reply | undefined {
  const id = params.get("reply") ?? "";
  return (/^[1-9]\d*$/.test(id) && replies.find((r) => String(r.id) === id)) || replies[0];
}

/** initials are the first letters of a name's first two words: "Harbour Dental Care" is "HD". */
export const initials = (name: string) =>
  name
    .split(/\s+/)
    .filter(Boolean)
    .slice(0, 2)
    .map((w) => [...w][0])
    .join("")
    .toUpperCase();
