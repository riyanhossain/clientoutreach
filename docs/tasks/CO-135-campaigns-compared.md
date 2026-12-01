---
id: CO-135
title: Campaigns compared side by side
milestone: R7
wave: 43
priority: P1
size: M
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-131, CO-132]
owns: [internal/web/campaigns.go, internal/web/campaigns_test.go, internal/web/campaigns_compare*.go, internal/web/templates/campaigns/list.html]
---

## Context
"Which segment and channel deserve more volume?" (PRD §7.2). The Campaigns screen lists campaigns with their enrolment counts only. R7 makes it the side-by-side comparison version 1 promised, with sample sizes and ranges, so a few replies are never read as a finding. Names and rules: architecture-fleet §17.

## Change
1. **`GET /campaigns`** shows every campaign side by side, as in `design/out/campaigns.html`: the columns in that design, from `Deps.Results.Campaigns`, with `?days=30`, `90` (the default) or `0` for all.
2. Every rate goes through `results.Range.Words`: its range from 20 counted, counts and "too few to say" below. Cost per positive reply only when there is one.
3. The note under the table says what "counted" means and how many contacted leads are still waiting for replies.
4. No campaign is named better than another (§17.2). The create form and the links to each campaign stay as they are.

## Interfaces
- **Consumes:** from CO-132, `web.Deps.Results`, `results.Service.Campaigns`, `results.Arm` and its rates, `results.Range.Words`, `results.ShowRateFrom` and `results.SettleDays`; `design/out/campaigns.html` (CO-131).
- **Produces:** nothing new; the changed `GET /campaigns`.

## Constraints
- Handlers stay thin: parse, call `results`, render. No SQL in the handler.
- Plain words; no table names or ids on screen.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestCampaignsComparedSideBySide`
- [ ] `TestCampaignRatesBelowTwentyShowCounts`
- [ ] `TestCampaignsShowWhoIsStillWaiting`
- [ ] `TestCampaignsNameNoWinner`
- [ ] `TestCampaignsWindowChoice`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD §7.2 and §7.4 · architecture-fleet §17.2 and §17.5
