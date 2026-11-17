---
id: CO-134
title: The suggestion register keeps only suggestions with evidence
milestone: R7
wave: 43
priority: P0
size: M
area: improve
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-130, CO-132]
owns: [internal/improve/improve*.go, internal/improve/suggestion*.go]
---

## Context
A suggestion is worth showing only with its evidence, and only when the sample is big enough to mean something (R7-3). This task builds the register in the `improve` package, which enforces that where suggestions are stored, so no later code path can store one without evidence. The weekly run fills it (CO-138, CO-141); the owner's Apply (CO-137) and the screens (CO-140, CO-142) read it. Names and rules: architecture-fleet §17.

## Change
1. **`improve.New`** with the signature in §17.4, and the `Suggestion`, `Evidence` and `Before` types, kinds and constants. Wire it in `internal/app/wire.go` and add `Deps.Improve` to `web.Deps`.
2. **`Save`** refuses with `ErrNoEvidence` and `ErrRepeat` as §17.6 says, stores `before_json` and `evidence_json`, and records `suggestion.made` in the same transaction. It also refuses a `try_variant` whose `NewName` the campaign already has, active or not. `Save` wraps an unexported save on a caller's transaction, which the weekly run uses to write a review and its suggestions together.
3. **`Get`, `List` and `CountOpen`.**
4. **`Dismiss`**, with `suggestion.dismissed`, and `ErrNotOpen` for a suggestion that isn't open.

## Interfaces
- **Consumes:** the `suggestions` and `reviews` tables and `actionlog.SuggestionMade`, `SuggestionDismissed` (CO-130). From CO-132: `results.Arm`, `Verdict`, `StepEdit`, `Reason`, `Compare` and `MinCounted`. Also `campaign.Service.Get`, `campaign.Variant`, `campaign.Step`; `llm.Client`; R4's strategy service type (architecture-fleet §17.7, pinned by the PM before dispatch).
- **Produces:** `improve.New`, `Save`, `Get`, `List`, `CountOpen` and `Dismiss`, plus §17.4's types, kinds and constants, and `ErrNoEvidence`, `ErrRepeat` and `ErrNotOpen`; `web.Deps.Improve`.

## Constraints
- The register never changes a campaign or a strategy. Only Apply does (CO-137, R7-1).
- No brief, message or reason in an action's `Detail`.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSaveRefusesWithoutEvidence`
- [ ] `TestSaveRefusesBelowTheMinimum`, for each kind
- [ ] `TestRetireNeedsAClearVerdictForTheWorseAngle`
- [ ] `TestRetireNeverRemovesTheLastAngle`
- [ ] `TestTryVariantNeedsANewName`
- [ ] `TestSaveRefusesARepeat` (open, or dismissed under `QuietDays` ago)
- [ ] `TestDismissIsFinal`
- [ ] `TestCountOpen`
- [ ] `make verify` is green.

## References
PRD-v2 §7 · architecture-fleet §17.4, §17.6 and §17.7
