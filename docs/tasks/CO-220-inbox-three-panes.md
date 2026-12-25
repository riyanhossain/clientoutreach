---
id: CO-220
title: The inbox in three panes
milestone: R11
wave: 66
priority: P1
size: M
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-217]
owns: [web/src/routes/inbox/**]
---

## Context
The inbox is a list of reply cards today; answering one means opening the lead's page. The R11 mockup (`design/web-r11/inbox.html`) puts the replies, the conversation and the lead side by side.

What exists:
- `Inbox.tsx` reads `GET /api/agents/{id}/inbox` (`?class=` filters): each reply's lead, class, summary, body, `item_id` (the pending approval holding its drafted answer, 0 when none) and whether it is pinned. `Alerts.tsx` (CO-212) shows the unread alerts above it.
- `GET /api/agents/{id}/leads/{lid}` gives a lead's conversation, its drafted `answer`, timeline, contacts and stage.
- `internal/inbox/reply.go` drafts an answer to an interested, question or not-now reply and submits it for approval; nothing is sent until the owner approves it. Approving goes through the approvals route and the guard.
- CO-217 made `DraftedAnswer` (`routes/leads/DraftedAnswer.tsx`) reusable. `Timeline` (`LeadEvidence.tsx`), `LeadNote` and `WriteMyOwn` (`LeadActions.tsx`) are already exported, and `replyStart` (`format.ts`) says what the owner's own answer starts from.
- There is no route for sent mail, so there is no Sent tab (architecture-r11 §12).

## Target
The inbox as Alerts above three panes, the replies, the thread and the lead, and one pane at a time on a phone (architecture-r11 §7, §8).

## Change
1. **Layout.** `PageHeader` with the replies sentence; `Alerts` above, restyled as a `Panel`; then three panes from 1280 px: the replies (300px), the thread, and the lead (280px). From 861 to 1279 px the lead pane opens from "Lead details" in the thread's header. Below 861 px one pane at a time: the replies; the thread with "Replies" to go back; the lead with "Conversation" to go back.
2. **The replies.** "Replies" with the total; the class chips with their counts (`?class=`, as today); each row with the lead's initials, name, relative time, the summary on two lines, the class pill and "Answer drafted" (the `accent` pill) when `item_id` is above 0. Waiting replies stay on top, as the server orders them. The chosen row has the `active` fill.
3. **The chosen reply** is `?reply=`. `chosenReply(params, replies)` takes it only when it is a whole number naming a listed reply, and otherwise the first reply. On a phone, no `?reply=` shows the list.
4. **The thread** reads `GET /api/agents/{id}/leads/{lead_id}` for the chosen reply: the subject and the lead with the address it came to; the class pill; the conversation with every message but the newest two folded to one line; then `DraftedAnswer` when an answer waits, or Write my own when `replyStart` allows one.
5. **The lead pane,** from the same answer: initials, name, place, "Open lead" and the website; `Rows stacked` for the contacts, stage, score, found by and segment; "Everything that happened" (`Timeline`, newest first) and `LeadNote`.
6. Split `Inbox.tsx` into the panes inside `routes/inbox/`.

## Interfaces
- **Consumes:** `GET /api/agents/{id}/inbox`, `GET /api/agents/{id}/alerts` and its read action, `GET /api/agents/{id}/leads/{lid}`, and the actions `DraftedAnswer`, `WriteMyOwn` and `LeadNote` already post.
- **Produces:** `chosenReply`.

## Constraints
- No API change: nothing under `internal/` changes. The inbox never approves, edits or sends anything itself; every action is the lead page's, through the same routes and the guard.
- A drafted answer is not editable in the inbox: it is edited or rejected in Approvals, as on the lead page.
- The agent ID comes from `agentOf(location.pathname)`. A reply ID from `?reply=` and a lead ID from the inbox's answer reach an API path only as whole numbers.
- Text from a lead or a model is text: no `dangerouslySetInnerHTML`, bodies with `whitespace-pre-line`.
- Mail that matched no lead is never shown: the alert holds only its count (R10-3).
- No new dependency. Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark), 1024 px and 390 px (the list, the thread, the lead), with an answer waiting, a reply with none, and no replies.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `Inbox.test.tsx`: "a reply ID from the address is used only when it is a whole number naming a listed reply"; "the thread shows the drafted answer with Approve and send when one waits"; "a reply with no drafted answer offers Write my own"; "the lead pane shows the lead's contacts, stage and note box".
- [ ] The existing `Alerts.test.tsx` tests pass.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/inbox-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §2 (decision 5), §7, §8, §12 · design/web-r11/inbox.html · architecture-r10 §8 · CO-158, CO-180, CO-212, CO-217
