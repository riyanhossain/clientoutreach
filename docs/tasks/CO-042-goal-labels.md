---
id: CO-042
title: The goal's last stage on every screen
milestone: R2
wave: 11
priority: P1
size: S
area: web
difficulty: D1
profile: claude-sonnet
reviewers: []
depends_on: [CO-032]
owns: [internal/web/leads_detail.go, internal/web/leads_detail_test.go, internal/web/overview.go, internal/web/overview_test.go]
---

## Context
CO-032 added `goalStageLabel(st, goal)` in `internal/web/leads.go`, so the last pipeline stage reads "Call booked" for `book_calls` and "Signed up" for `get_signups` (architecture-fleet §8). The Leads list uses it. The lead page and the Overview funnel still call `stageLabel`, so a `get_signups` bot shows "Call booked" there.

## Target
`internal/web/leads_detail.go`, `internal/web/overview.go`.

## Change
1. **Lead page** (`leads_detail.go`): the stage badge, the stage drop-down's options and the timeline's "Moved to …" line use `goalStageLabel` with the bot's goal from `settings.Store.BotGoal`.
2. **Overview** (`overview.go`): the funnel rows use `goalStageLabel` the same way.

## Interfaces
- **Consumes:** `goalStageLabel` (CO-032, `internal/web/leads.go`), `settings.Store.BotGoal`.
- **Produces:** nothing new.

## Constraints
- Don't edit `leads.go` or any other file outside `owns`. If `goalStageLabel` needs a change, ask.
- Read the goal once per request, not once per row.

## Ownership
May edit the four files in `owns`.

## Acceptance
- [ ] `TestLeadPageLabelsLastStageByGoal`: with goal `get_signups`, the badge, the drop-down and a "Moved to" timeline line say "Signed up"; with `book_calls`, "Call booked".
- [ ] `TestOverviewFunnelLabelsLastStageByGoal`, both goals.
- [ ] `make verify` is green.
