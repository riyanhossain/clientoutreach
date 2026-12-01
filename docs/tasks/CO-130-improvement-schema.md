---
id: CO-130
title: Improvement tables, action types and the suggestions count
milestone: R7
wave: 42
priority: P0
size: M
area: store
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-129]
owns: [internal/store/migrations/*_improvement.sql, internal/store/improvement_test.go, internal/store/schema_test.go, internal/actionlog/types*.go, internal/fleetclient/types*.go]
---

## Context
R7 helps the owner improve: campaigns compared, experiments, draft quality and weekly suggestions (PRD-v2 §7 and §16). This task lands the only R7 migration and the shared names the other R7 tasks build on, so no later wave changes a schema or a shared type. Names and rules: architecture-fleet §17.

## Change
1. **Migration `NNNN_improvement.sql`**, with the next free number on `main` when you start: the `experiments`, `reviews` and `suggestions` tables of §17.3, with their checks, foreign keys and partial unique indexes. Triggers keep an ended experiment, a review and a decided suggestion from changing, and keep any row of the three from being deleted.
2. **Action types:** add the seven R7 types of §17.5 to `actionlog` as `ExperimentStarted`, `ExperimentEnded`, `ReviewWritten`, `SuggestionMade`, `SuggestionApplied`, `SuggestionDismissed` and `SuggestionStale`, and to `knownType`.
3. **`fleetclient.Summary.NeedsYou.Suggestions int`**: declared only. CO-140 fills and shows it.

## Interfaces
- **Consumes:** architecture §4's conventions; the `campaigns` and `variants` tables; `actionlog.knownType`; `fleetclient.Summary`.
- **Produces:** the tables `experiments`, `reviews` and `suggestions`; the seven action-type constants; `fleetclient.Summary.NeedsYou.Suggestions`.

## Constraints
- Additive only: every existing test passes unchanged. Never edit an earlier migration.
- No other task touches a migration while this one is open, and no other R7 task adds one.
- No settings keys: R7's thresholds are constants in code (§17.1).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestImprovementMigrationAddsTables` (the columns, checks and foreign keys of §17.3)
- [ ] `TestOneRunningExperimentPerCampaign`
- [ ] `TestEndedExperimentNeverChanges`
- [ ] `TestOneOpenSuggestionPerTarget`
- [ ] `TestDecidedSuggestionNeverChanges`, and no suggestion, review or experiment is deleted
- [ ] `TestReviewWeekIsUnique`
- [ ] `TestR7ActionTypesAreKnown`
- [ ] `TestSummaryCarriesOpenSuggestions` (the field survives a JSON round trip)
- [ ] `make verify` is green.

## References
PRD-v2 §7 and §16 · architecture-fleet §17.3–§17.5
