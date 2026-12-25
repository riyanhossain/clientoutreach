---
id: CO-214
title: The overviews and Needs you in the new look
milestone: R11
wave: 65
priority: P1
size: M
area: webapp
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/agent-overview/**, web/src/routes/overview/**, web/src/routes/needs/**]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. One agent's overview is the dashboard the owner opens first; its mockup is `design/web-r11/overview.html`.

What exists:
- `AgentOverview.tsx` reads `GET /api/agents/{id}/overview` (`funnel.ts` has its shape) and `GET /api/agents`. It shows three figures (waiting on you, replies, model spend), the pipeline, the channels table, Needs you in the aside, and sequences in flight.
- The overview's JSON has no bounce rate. Each channel has `first_today` of `first_cap`: the first contacts sent today against the cap they count towards.
- `GET /api/agents/{id}/campaigns?days=30` lists the campaigns with their status and rates (`routes/campaigns/Campaigns.tsx` reads it with `days` 30, 90 or 0).
- The all-agents `Overview.tsx` and `Needs.tsx` (with `NeedRow.tsx`) draw their own headers and rows.

## Target
The two overviews and Needs you in the R11 look, with one agent's overview as its mockup (architecture-r11 §7).

## Change
1. **Header.** `PageHeader`: "Overview", a Running or Paused pill from the agent's `state`, the sentence "N waiting on you. M urgent." (or "Nothing is waiting on you."), Pause sending or Resume, and Review drafts as the one primary button when drafts wait. The period switch and "Updated" stay under it. The paused notice stays.
2. **Four metric cards** (`Kpis`):
   - "First contacts today": the email channel's `first_today` of `first_cap`, with a meter, an icon in the orange tint, and the note "Email, against today's cap". With no email channel, "–" and "No email channel yet".
   - "Replies, N days": the funnel's Replied count, with today's conversion note.
   - "Positive, N days": the funnel's Positive count, `tone: "positive"`, with its conversion of Replied.
   - "Model spend today": spend of the budget, with a grey meter and the period's spend as the note.
   `firstContacts(channels)` in `funnel.ts` picks the email channel's two counts, or null.
3. **Needs you** becomes a `Panel` of rows: an icon, what, the note and the action button, each linking where it does today. Empty: "Nothing needs you right now."
4. **Campaigns** is a new `Panel`: each campaign of `GET /api/agents/{id}/campaigns?days=30` with its name (linking the campaign), status pill, contacted and waiting, replies and positive per 100 as the server words them, and a link to all campaigns. "No campaigns yet." when there are none. A failed read shows its own line in the panel and leaves the rest of the screen.
5. **Pipeline, Channels and Sequences in flight** stay, each a `Panel` with an icon.
6. **The all-agents Overview and Needs you** take `PageHeader`, `Kpis` with icons, and `Panel`; every fact and action they have stays.

## Interfaces
- **Consumes:** `GET /api/agents/{id}/overview`, `GET /api/agents`, `GET /api/agents/{id}/campaigns?days=30`, `GET /api/overview`, `GET /api/needs`, as they are.
- **Produces:** `firstContacts` in `funnel.ts`.

## Constraints
- No API change: nothing under `internal/` changes. The campaigns summary reads the existing route; no figure is computed that the server does not give, apart from picking the email channel.
- A figure is green only by its fixed meaning (positive replies), never by a threshold the browser decides.
- The agent ID comes from `agentOf(location.pathname)`; a campaign ID goes into a link only as the number the server sent.
- Text from a lead or a campaign name is text.
- No new dependency. Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark) and 390 px of one agent's overview (with and without drafts waiting, and paused), the all-agents Overview and Needs you.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `funnel.test.ts`: "first contacts come from the email channel's first_today and first_cap"; "with no email channel there is no first-contacts figure".
- [ ] `AgentOverview.test.tsx`: "the campaigns summary lists each campaign with its status and rates"; "a failed campaigns read leaves the rest of the overview".
- [ ] The existing `AgentOverview.test.tsx`, `figures.test.ts` and `Needs.test.tsx` tests pass, changed only where a label moved.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/overview-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §3, §7, §12 · design/web-r11/overview.html · CO-156, CO-178
