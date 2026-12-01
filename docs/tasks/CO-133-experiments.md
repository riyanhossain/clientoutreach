---
id: CO-133
title: Experiments follow each campaign's angles
milestone: R7
wave: 43
priority: P0
size: M
area: improve
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-130, CO-132]
owns: [internal/experiment/**]
---

## Context
A campaign with two or more angles already gives each new lead one at random (PRD §7.4). An experiment makes that a fair test: it compares the angles only on leads enrolled while all of them were in use, against a minimum sample fixed in advance. It never changes who is contacted (R7-5). Names and rules: architecture-fleet §17.

## Change
1. **`experiment.watch`**, every hour: start, end and restart experiments as §17.6 says, each change with its action in one transaction. Register and schedule it in `internal/app/wire.go`, and add `Deps.Experiments` to `web.Deps`.
2. **`Outcome`**: the arms (`results.Arms` from `StartedAt` to `EndedAt`, or to now while running), `results.Compare`'s verdict, and `DaysToGo` from each arm's enrolments over the last 14 days.
3. **`List`** and **`FindRunning`**.

## Interfaces
- **Consumes:** the `experiments` table and `actionlog.ExperimentStarted`, `ExperimentEnded` (CO-130); `results.Service.Arms`, `results.Compare`, `results.MinCounted`, `results.SettleDays` (CO-132); `variants.active`; `store.InTx`; job registration in `wire.go`.
- **Produces:** every `experiment` name in §17.4; the job kind `experiment.watch`; `web.Deps.Experiments`.

## Constraints
- Reads campaigns and variants; writes only `experiments` and its actions. Nothing here touches enrolment, approval, trust, caps or sending (R7-5).
- Idempotent: a second watch with nothing changed writes nothing.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestTwoActiveAnglesStartAnExperiment`
- [ ] `TestChangedAnglesEndAndStartAgain`
- [ ] `TestOneAngleLeftEndsTheExperiment`
- [ ] `TestPausingACampaignEndsNothing`
- [ ] `TestWatchTwiceChangesNothing`
- [ ] `TestOutcomeCountsOnlyLeadsEnrolledDuringIt`
- [ ] `TestDaysToGoFromRecentPace`, and -1 with no enrolments in the last 14 days
- [ ] `TestExperimentChangesNothingElse` (enrolments, angles, campaign, trust and caps unchanged)
- [ ] `make verify` is green.

## References
PRD §7.2 and §7.4 · PRD-v2 §7 · architecture-fleet §17.4–§17.6
