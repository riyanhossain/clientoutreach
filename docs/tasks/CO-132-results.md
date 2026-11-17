---
id: CO-132
title: Counts, rates and how sure they are
milestone: R7
wave: 42
priority: P0
size: L
area: improve
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-129]
owns: [internal/results/**]
---

## Context
Every R7 screen and suggestion stands on the same numbers: how many leads were contacted, how many replied, how many were positive, and how sure anyone can be with so few. This task builds the read-only `results` package that computes them, draft quality included, so no later task counts differently. Version 1 asked that comparisons always show sample size and never present a few replies as a finding (PRD §7.4). Names and rules: architecture-fleet §17.

## Change
1. **The measures of §17.2:** enrolled, contacted, counted (at least `SettleDays` since the first contact), replied, positive, stops and cost. Compute them per campaign (`Campaigns`) and per angle (`Arms`), for leads enrolled in a window. `Activity` counts what happened in a window, per campaign.
2. **How sure:** `RangeOf` is the 95% Wilson score range. `Range.Words` writes it in plain words, or the counts and "too few to say" below `ShowRateFrom`. `Compare` follows §17.2's four rules, first match wins, and its words give the counts and what is missing.
3. **Draft quality:** `Quality`, `Reasons`, `StepEdits` and `Checks`, using §17.2's meanings of owner-decided, edited, unchanged and trusted. Group by whatever item kinds exist, so the kinds R5 and R6 added need no change.
4. **`WeekStart`**: Monday 00:00 in the `working_hours` time zone.
5. Add `Deps.Results` to `web.Deps` and wire `results.New` in `internal/app/wire.go`.

## Interfaces
- **Consumes:** `store.Ms`, `store.FromMs`; `settings.Store.WorkingHours`; `clock.Clock`; the tables and columns named in §17.3. Also the action types `approval.approved` (its `kind`, `edited` and `cause`), `approval.rejected`, `draft.checked` and `draft.escalated`; the reply classes of architecture §6.4; the lead stages of architecture §3.1.
- **Produces:** every `results` name in §17.4 except `Edit` and `Edits` (CO-141); `web.Deps.Results`.

## Constraints
- Read-only: no INSERT, UPDATE or DELETE anywhere in the package.
- Standard library only (`math` for the range). Count in SQL where it is plain counting; no caches.
- Never contact a real person or a live account; tests use in-process fakes and seeded rows.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestRangeOfMatchesWilson` (table-driven, including 0 of 0 and 0 of 20)
- [ ] `TestWordsBelowTwentyAreCounts`
- [ ] `TestOnlySettledContactsAreCounted`
- [ ] `TestAutoRepliesBouncesAndSpamAreNotReplies`
- [ ] `TestPositiveIncludesStagesMarkedByHand`
- [ ] `TestArmsCountOnlyLeadsEnrolledInTheWindow`
- [ ] `TestCostCountsOnlyTheArmsLeads`
- [ ] `TestCompareTooEarlySaysWhatIsMissing`
- [ ] `TestCompareNoClearDifferenceWhenRangesOverlap`
- [ ] `TestCompareMixedWhenTheBetterAngleHasMoreStops`
- [ ] `TestCompareClear`
- [ ] `TestQualitySplitsUnchangedEditedRejected`, with trusted approvals apart
- [ ] `TestQualityGroupsByKindAndPromptVersion`
- [ ] `TestReasonsAreGroupedAndCounted`
- [ ] `TestStepEditsCountsEachStep`
- [ ] `TestChecksCountsFactChecksAndMissingFacts`
- [ ] `TestWeekStartUsesTheBotsTimeZone`
- [ ] `make verify` is green.

## References
PRD §7.2 and §7.4 · PRD-v2 §7 · architecture-fleet §17.2–§17.4
