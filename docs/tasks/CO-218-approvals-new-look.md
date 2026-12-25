---
id: CO-218
title: Approvals in the new look
milestone: R11
wave: 65
priority: P1
size: S
area: webapp
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/approvals/**]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. Approvals is where every draft waits for the owner. Its mockup is `design/web-r11/approvals.html`.

What exists:
- `Approvals.tsx`: the summary, the waiting-posts notice, and two panes: the queue (a segmented filter with counts, groups of rows) and the chosen item (`?item=`). Below 861 px it shows the queue or the item with a way back.
- `Detail.tsx`: the item's header with Reject, Snooze, Edit and the approve button, the emails of a sequence as tabs with their dates, `Email.tsx` and `Aside.tsx`. A threaded follow-up's subject is shown and not editable (R10).

## Target
Approvals in the R11 look, with every decision working as today (architecture-r11 §7).

## Change
1. **Header.** `PageHeader` with the summary sentence; the note about what waits stays on the right from the frame width up.
2. **The queue.** The filters as chips with their counts (Social only when there is a social item or it is chosen, as today); each row with the name, how long it has waited, the urgent pill and its line; the chosen row with the `active` fill and an orange line on its left edge.
3. **The item.** The name with its pills and the place and campaign under it; then the actions in one row (Reject, Snooze, Edit, and the approve button as the one primary) with the sequence line under them.
4. **The emails** of a sequence as `Tabs`, each with its date as the count pill. `Email.tsx` and `Aside.tsx` take the new tokens; the aside's sections keep their rules between them.

## Interfaces
- **Consumes:** the approvals and messages routes as they are.
- **Produces:** nothing new.

## Constraints
- No API change: nothing under `internal/` changes. Every decision still posts where it does today.
- The agent ID comes from `agentOf(location.pathname)`. Replace `useParams()` in `Approvals.tsx` with it, as coding-standards §10 requires. The item ID from `?item=` is used only when it is a whole number.
- A draft's text is text.
- No new dependency. Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark) and 390 px of a sequence, a reply, a spot check, a social item, a threaded email 2, and the phone's queue and item.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `Approvals.test.tsx`: "the Social chip shows only when there is a social item or it is chosen"; "an item in the address that is not a whole number chooses the first row".
- [ ] The existing `items.test.ts` and `Aside.test.tsx` tests pass.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/approvals-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7, §10 · design/web-r11/approvals.html · CO-157, CO-179, CO-205
