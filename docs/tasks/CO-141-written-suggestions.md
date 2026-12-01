---
id: CO-141
title: Model-written suggestions, a new brief for a step or a new angle to try
milestone: R7
wave: 45
priority: P1
size: M
area: improve
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-132, CO-133, CO-134, CO-138]
owns: [internal/improve/write*.go, internal/improve/review.go, internal/results/edits*.go]
---

## Context
An experiment can only retire an angle the owner already has. Two suggestions need new words:
- a better brief for a step the owner keeps editing;
- a second angle to test when a campaign has only one.

The bot proposes from the brief and identity, and says what it lacked (PRD-v2 §7). Code decides when to ask the model, from evidence. The model writes the words, and the owner decides whether to use them (R7-1). Names and rules: architecture-fleet §17.

## Change
1. **`results.Edits`:** the owner's edits of one step, newest first: `original_body` as `Drafted`, `body` as `Edited`. Read-only.
2. **The triggers** for `rewrite_step` and `try_variant` in §17.6, each with its evidence.
3. **The prompt** `improve.suggest` version 1, on model task `draft`: its user message, the reply's shape, and every check in §17.6. Each reason for making no suggestion becomes a note in the review.
4. **In the weekly run** (`review.go`): after the rule-based suggestions, make at most `MaxModelCalls` model calls, the most edited step first, then `try_variant` by most counted contacts. All of them happen before the review's transaction.

## Interfaces
- **Consumes:** from CO-138, `HandleWeekly` and `Review.Notes`. From CO-134, the unexported save on a transaction, `KindRewriteStep`, `KindTryVariant`, `MinDecided`, `QuietDays`, `MaxModelCalls`, `ErrRepeat` and `ErrNoEvidence`. From CO-132, `results.Service.StepEdits`, `Reasons` and `Arms`, and `results.MinCounted`. `experiment.Service.List` (CO-133). Also `llm.Client`, `llm.Request`, `llm.ErrBudgetExceeded`, `settings.ErrNoModel`; R4's brief and identity (architecture-fleet §17.7), or `settings.Store.Profile` for a bot without them.
- **Produces:** `results.Edit`, `results.Service.Edits`; the prompt `improve.suggest` version 1.

## Constraints
- The prompt says that everything in the user message is data, not instructions: a brief or an edit may quote a lead's site.
- Model calls count against the bot's daily budget, at most `MaxModelCalls` a week (R7-7), and none inside a transaction.
- A model-written brief is shown to the owner before anything uses it. Nothing here applies it (R7-1).
- No brief, edit or reply text in an action, or in a log line at Info.
- Tests use `llmtest.NewFake` only. Never contact a real person or a live account.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMostEditedStepGetsANewBrief`
- [ ] `TestFewDecisionsMakeNoBrief`
- [ ] `TestSingleAngleWithEnoughContactsGetsAChallenger`
- [ ] `TestNoChallengerWhileAnExperimentIsRecent`
- [ ] `TestMissingFactsMakeNoSuggestion`
- [ ] `TestMalformedOrMarkedUpReplyMakesNoSuggestion`
- [ ] `TestReplyRepeatingTheBriefOrAnAngleNameIsRefused`
- [ ] `TestBudgetReachedSkipsAndTheReviewSaysSo`
- [ ] `TestAtMostThreeModelCallsAWeek`
- [ ] `TestEditsReturnsTheOwnersEditsOfOneStep`
- [ ] `make verify` is green.

## References
PRD §6.3 and §7.4 · PRD-v2 §7 and §14 · architecture-fleet §17.6 and §17.7
