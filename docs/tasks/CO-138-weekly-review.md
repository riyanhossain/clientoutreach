---
id: CO-138
title: The weekly review, and suggestions from experiments
milestone: R7
wave: 44
priority: P0
size: M
area: improve
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-130, CO-132, CO-133, CO-134]
owns: [internal/improve/review*.go]
---

## Context
Once a week the bot compares results with the strategy and suggests changes (PRD-v2 §7). Version 1 asked for a review that says what improved, what declined, and specific changes (PRD §7.4). This task writes the weekly review and the rule-based suggestion: retire the worse angle of an experiment with a clear verdict. Model-written suggestions come in CO-141. Names and rules: architecture-fleet §17.

## Change
1. **`improve.weekly`**, every 24 hours: `HandleWeekly` writes the review for the last full week when none exists, as §17.6 says. Register and schedule it in `internal/app/wire.go`.
2. **The `Review`:**
   - per campaign: that week's `Activity`, `Recent`, `Earlier` and the `Trend`;
   - each experiment's outcome;
   - that week's `Quality`;
   - notes in plain words, such as "Nothing to compare yet".
3. **`retire_variant`:** for each running experiment whose verdict is `clear`, save a suggestion to retire the worse angle, with the experiment's arms and verdict as evidence. `ErrRepeat` and `ErrNoEvidence` skip it.
4. **One transaction** writes the review, its suggestions (each with `suggestion.made`) and `review.written`.
5. **`FindLatestReview`.**

## Interfaces
- **Consumes:** `improve.Service`, the unexported save on a transaction, `Suggestion`, `Evidence`, `KindRetireVariant`, `ErrRepeat` and `ErrNoEvidence` (CO-134). `experiment.Service.List` and `Outcome` (CO-133). From CO-132: `results.Service.Activity`, `Campaigns`, `Quality` and `WeekStart`, plus `results.Compare` and `SettleDays`. The `reviews` table and `actionlog.ReviewWritten` (CO-130).
- **Produces:** `improve.Service.HandleWeekly`, `FindLatestReview`, `Review`, `CampaignWeek`; the job kind `improve.weekly`.

## Constraints
- The weekly run changes no strategy, campaign, angle or step (R7-1); it only writes reviews and suggestions.
- At most one review per week, however many runs or sleeps.
- "Improved" or "declined" only on a clear verdict (R7-4).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestWeeklyWritesOneReviewPerWeek`
- [ ] `TestReviewAfterSleepCoversTheLastFullWeek`
- [ ] `TestClearExperimentSuggestsRetiringTheWorseAngle`
- [ ] `TestNoSuggestionWhileTooEarly`
- [ ] `TestNoRepeatOfAnOpenOrRecentlyDismissedSuggestion`
- [ ] `TestTrendSaysImprovedOrDeclinedOnlyWhenClear`
- [ ] `TestWeeklyChangesNoStrategyOrCampaign`
- [ ] `TestEmptyBotGetsAnEmptyReview`
- [ ] `make verify` is green.

## References
PRD §7.4 · PRD-v2 §7 · architecture-fleet §17.4–§17.6
