---
id: CO-217
title: Leads and a lead in the new look, and the filters that forget
milestone: R11
wave: 65
priority: P1
size: M
area: webapp
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/leads/**]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. The Leads list's mockup is `design/web-r11/leads.html`; the lead page follows the same panels.

A fault found by CO-210: after a filter is applied, the Stage and Country selects still show "Any stage" and "Any country". `Filter` sets `defaultValue` on first render, before `GET .../leads` has answered, so the options do not exist yet; the browser picks "Any…", and a later `defaultValue` is ignored. The list itself is filtered correctly.

What exists:
- `Leads.tsx` (343 lines): the summary sentence, the filter form, Download (CO-210), the table, paging, Add a lead and Import a CSV file. `summary` holds the total and the leads now at Qualified, Contacted and Replied.
- `Lead.tsx` (293 lines): the header, three tabs, the conversation with `DraftedAnswer` (not exported), and the rail (verification, the sequence, why it qualified, contact, stage, note).
- CO-220 builds the inbox's thread and lead pane from these pieces in wave 66.

## Target
Leads and a lead in the R11 look, the filters showing what is applied, and the drafted answer ready for the inbox (architecture-r11 §7).

## Change
1. **The fix.** Each filter select shows the applied value once its options exist: render it with the value from the address after the options arrive (for example keyed on the options, or controlled from `params`). The search box keeps its value too.
2. **Leads' header.** `PageHeader` with the summary sentence and Download as an outline button, still carrying the applied filters (CO-210).
3. **Four metric cards** from `summary`: Leads ("At every stage"), Qualified, Contacted, Replied (each "Now at this stage"), with icons.
4. **The table** inside a `Panel`, with the filter form as its toolbar and the page range on the right; stage pills and notes as today; paging in the panel's foot. Add a lead and Import a CSV file as `Panel`s below.
5. **A lead.** `PageHeader` with the stage and reply pills and the actions; the three tabs as `Tabs` with counts; the rail as `Panel`s with icons, Contact as `Rows`.
6. **The drafted answer** moves to `routes/leads/DraftedAnswer.tsx`, exported, and takes the mockup's look (`design/web-r11/inbox.html`): an orange-tinted head with "Drafted for you" and how long it has waited, the text, and in its foot "Nothing is sent until you approve it.", Write my own, Edit or reject in Approvals and Approve and send. It approves through the approvals route as today. `Lead.tsx` uses it.

## Interfaces
- **Consumes:** the leads routes as they are.
- **Produces:** `DraftedAnswer` (`routes/leads/DraftedAnswer.tsx`). CO-220 uses it, with `Timeline`, `LeadNote` and `WriteMyOwn`, in the inbox.

## Constraints
- No API change: nothing under `internal/` changes. Approving still goes through `POST /api/agents/{id}/approvals/{item}/approve`, so the guard decides.
- The agent ID comes from `agentOf(location.pathname)`; the lead ID from the path is used only when it is a whole number, as today.
- Text from a lead, a site or a model is text.
- No new dependency. `Leads.tsx` and `Lead.tsx` stay under 400 lines; split inside `routes/leads/` if needed.
- Screens: screenshots at 1440 px (light and dark) and 390 px of Leads with a stage and a country filter applied, and a lead on each tab with a drafted answer.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `Leads.test.tsx`: "the Stage and Country filters show the applied filter once their options arrive" (opened at `?stage=qualified&country=US`, the API answering after the first render); "Download carries the applied filters".
- [ ] `DraftedAnswer.test.tsx`: "approving the drafted answer posts to its item's approvals route"; "the drafted answer links its item in Approvals".
- [ ] The existing `format.test.ts`, `LeadActions.test.tsx`, `LeadNote.test.tsx` and `LeadVerdict.test.tsx` tests pass.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/leads-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7 · design/web-r11/leads.html, inbox.html · CO-158, CO-180, CO-209, CO-210
