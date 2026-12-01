---
id: CO-137
title: Applying a suggestion, only on the owner's word
milestone: R7
wave: 44
priority: P0
size: M
area: improve
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-130, CO-134]
owns: [internal/improve/apply*.go, internal/improve/improve.go]
---

## Context
R7 is done when the owner applies a suggested strategy change from evidence (PRD-v2 §16). The bot only suggests; a change happens only when the owner presses Apply (PRD-v2 §7, R7-1). Apply is the only R7 code that changes what new leads receive. It must change exactly one thing, the way the owner would by hand: never a guardrail, never twice, and never when out of date. Names and rules: architecture-fleet §17.

## Change
1. **`Apply`** follows the four steps in §17.6:
   1. only an open suggestion;
   2. the stale check against `Before`;
   3. the change, through R4's owner edit and approval for a campaign from a strategy section, or through `campaign.Service.Save` for any other campaign;
   4. `applied`, with `suggestion.applied` and its `through`.
2. **The three changes:**
   - `retire_variant` drops that angle from the campaign's active angles;
   - `try_variant` adds `NewName` with `NewBrief`, active;
   - `rewrite_step` sets that step's brief to `NewBrief`.

   Everything else in the campaign or the section passes through unchanged.
3. **`ErrStale`:** a campaign that changed since the suggestion was made marks it `stale` and records `suggestion.stale`.

## Interfaces
- **Consumes:** `improve.Service`, `Suggestion`, `Before`, `ErrNotOpen` (CO-134); `actionlog.SuggestionApplied`, `SuggestionStale` (CO-130); `campaign.Service.Get` and `Save`; R4's strategy names in architecture-fleet §17.7, pinned by the PM before dispatch.
- **Produces:** `improve.Service.Apply`, `improve.ErrStale`.

## Constraints
- Only the owner's POST calls it (CO-142); nothing else in the code does (R7-1).
- It changes one campaign's angles or one step's brief, nothing else (R7-2). Trust can only go back to review all.
- No transaction is held across the strategy or campaign call: the instance database has one connection.
- If R4's names can't express a one-section change as the owner's edit and approval, stop and ask.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestApplyRetiresAnAngleThroughTheStrategy`
- [ ] `TestApplyToACampaignWithoutAStrategyUsesSave`
- [ ] `TestApplyTryVariantAddsAnAngle`
- [ ] `TestApplyRewriteStepChangesOnlyThatBrief`
- [ ] `TestAppliedChangeReturnsCampaignToReviewAll`
- [ ] `TestApprovedSequencesFinishAsApproved`
- [ ] `TestApplyRefusesStaleAndMarksIt`
- [ ] `TestApplyTwiceIsRefused`, including after a stop between the change and the mark
- [ ] `TestDismissedCannotBeApplied`
- [ ] `TestApplyChangesNoGuardrail` (caps, ramps, mailboxes, budget, countries, working hours, do-not-contact and auto mode are the same before and after)
- [ ] `make verify` is green.

## References
PRD-v2 §7, §10 and §16 · architecture-fleet §17.6–§17.8
