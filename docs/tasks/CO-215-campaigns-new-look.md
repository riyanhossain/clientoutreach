---
id: CO-215
title: Campaigns in the new look: tabs and the sequence timeline
milestone: R11
wave: 65
priority: P1
size: M
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/campaigns/**, web/src/components/Tabs.tsx, web/src/components/Tabs.test.tsx]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. The campaign page is one long form today; its mockup (`design/web-r11/campaign.html`) splits it into tabs and draws the sequence as a numbered timeline.

What exists:
- `Campaigns.tsx` lists the campaigns with four figures and a comparison table, using its own `Kpi` and `StatusPill`.
- `Campaign.tsx` is one form: a header with Save, the warnings, then sections for Trust, Who to contact, Phrases (LinkedIn), Where to hunt and Countries (email), the steps (`CampaignSequence.tsx`), Replies by step (`StepResults.tsx`, R10) and Angles. One Save sends the whole form; the server's field errors show under their section.
- A step is `{ step_no, offset_days, brief }`. The agent writes each lead's emails from the brief, so a step has no subject or body of its own. Steps 2 and 3 go as replies in email 1's thread when email 1 went out by email (architecture-r10 §6).

## Target
The campaigns list and a campaign in the R11 look, with the sequence as a numbered timeline (architecture-r11 §7).

## Change
1. **The list.** `PageHeader` with the two New campaign buttons (New campaign is the primary). The four figures as `Kpis` with icons. The table inside a `Panel`; the status as a `Pill`.
2. **The campaign's header.** `PageHeader`: the name, a status pill and a trust pill (Trusted or Review all), the counts sentence, and Save changes (or Create campaign) as the one primary button. The warnings stay under it.
3. **Tabs** (`Tabs`), one form across them, one Save for all. An email campaign: Sequence (the number of steps), Angles (the number of angles), Who and where (the number of countries), Trust. A LinkedIn campaign: Who to contact, Phrases, Angles. The tab is kept in `?tab=`, accepted only from that list. A tab holding a field with an error is marked, and the error line at the top names it. `tabOf(field)` maps each field the server names to its tab.
4. **The sequence timeline.** Each step is a card beside a numbered circle in the orange tint, joined by a line: "Email n", when it goes (`stepWhen(steps, i)`: "Goes at the next free time" for a first step on day 0, otherwise "N days after email n-1"; nothing when a day is not a whole number), the Day input, Remove, and the brief in a quiet textarea. Steps 2 and 3 carry the "Re: email 1's subject" pill and the line "Goes as a reply in email 1's thread when email 1 went out by email; otherwise under its own subject." Add a step is an outline button. With no steps, the text about the standard three emails stays.
5. **Replies by step** becomes a `Panel` under the timeline, the step numbers in their circles.
6. **Trust, Who and where, Angles:** their content as today, in `Panel`s, without the old two-column section layout.

## Interfaces
- **Consumes:** the campaign routes as they are.
- **Produces:** `stepWhen`, `tabOf`, in `campaign-form.ts` or `campaign-utils.ts`.

## Constraints
- No API change: nothing under `internal/` changes. The "Re:" pill is a fixed explanation of R10's rule; the browser does not decide whether a step is threaded.
- The campaign ID from the path is accepted only as a whole number (`campaignIDParam`), as today; the agent ID comes from `agentOf(location.pathname)`.
- Nothing the form saves today is lost: every field is in some tab, and Save sends the whole form as now.
- No new dependency. Every file stays under 400 lines; split `Campaign.tsx` inside `routes/campaigns/` if it grows.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the list, an email campaign on each tab, one with a field error, a LinkedIn campaign and a new campaign.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] "each step after the first says how many days after the one before it it goes".
- [ ] "a first step on day 0 goes at the next free time".
- [ ] "a step whose day is not a whole number says nothing about when it goes".
- [ ] "a field error marks the tab that holds its field", over every field in `shownErrors`.
- [ ] "a tab in the address that is not in the list opens the first tab".
- [ ] The existing campaign tests pass (`campaign-form.test.ts`, `campaign-utils.test.ts`, `StepResults.test.tsx`).
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/campaign-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7, §12 · architecture-r10 §6, §9.1 · design/web-r11/campaign.html · CO-161, CO-177, CO-208
