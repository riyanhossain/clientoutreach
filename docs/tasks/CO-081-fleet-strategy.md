---
id: CO-081
title: The fleet shows each bot's strategy
milestone: R4
wave: 26
priority: P0
size: M
area: fleet
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-070, CO-071, CO-072]
owns: [internal/summary/**, internal/fleet/web/rows*.go, internal/fleet/web/fleetrow_test.go, internal/fleet/web/needs*.go, internal/fleet/web/welcome*.go, internal/fleet/web/bot*.go, internal/fleet/web/templates/**, internal/fleet/app/connect_test.go]
---

## Context
A bot without an approved strategy is planning (PRD-v2 §6.1 and §6.2), and a proposal waiting for the owner belongs in Needs you. The first run ends on the bot's proposed strategy (PRD-v2 §12.2, step 5). The summary carries counts only, and the type exists since CO-071. The designs are CO-072's. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/summary/`, `internal/fleet/web/rows.go`, `internal/fleet/web/needs.go`, `internal/fleet/web/welcome.go`, `internal/fleet/web/bot.go`, `internal/fleet/web/templates/`, and their tests.

## Change
1. **`summary`** fills `Summary.Strategy`: `Approved` when an approved version exists, `Waiting` as the number of proposed versions. These are read-only counts from `strategies`.
2. **The fleet row and the bot page** show "Planning" for a bot heard from without an approved strategy, as `fleet.html` does.
3. **Needs you:** one "Strategy to approve" item per bot with `Waiting` above zero, linking to that bot's Strategy screen (`http://127.0.0.1:780N/strategy`). It counts as 1 in the row's Needs figure, however many versions are waiting.
4. **The first run:**
   - The model step sets `plan` to the writing model, beside `draft`, `reply` and `review`.
   - The last step leads to the bot's Strategy screen.

## Interfaces
- **Consumes:** `fleetclient.Summary.Strategy`, the `strategies` table, the instance's `/strategy` route (CO-080).
- **Produces:** the summary's strategy counts and the fleet screens' strategy states.

## Constraints
- The summary never carries the brief, a section or any text: counts only (architecture-fleet §7).
- A stopped or stale bot shows dashes, never zeros or old figures as current (CO-037).
- Plain words; no container names or file paths on screen.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSummaryCountsWaitingStrategies`
- [ ] `TestFleetRowShowsNoApprovedStrategy`
- [ ] `TestNeedsYouListsStrategyToApprove`
- [ ] `TestFirstRunSetsPlanModel`
- [ ] `TestFirstRunEndsOnStrategy`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §6.1, §6.2, §12.2 and §13 · architecture-fleet §7, §11 and §14
