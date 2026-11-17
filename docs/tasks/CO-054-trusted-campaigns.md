---
id: CO-054
title: Trusted campaigns and spot checks
milestone: R3
wave: 19
priority: P0
size: L
area: approval
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-049]
owns: [internal/approval/**, internal/campaign/campaign.go, internal/campaign/campaign_test.go, internal/campaign/trust.go]
---

## Context
Approving 300 sequences a day by hand isn't possible, so a campaign can earn the right to send on its own (PRD-v2 §10, approved). This task is the trust logic; the fact check is CO-060 and the screens are CO-062. Names and rules: architecture-fleet §13.

## Change
1. `approval.Trust`, `SetTrust` and `ReviewAll` as in architecture-fleet §13.2, using `campaigns.trust` and `trust_since_at`.
2. **Becoming trusted:** a campaign becomes `trusted` when its last 20 owner-decided sequences since `trust_since_at` were approved without an edit (`original_body` shows edits). Each change records `campaign.trust_changed` with its cause.
3. **In a trusted campaign:** a sequence draft whose `Item.FactsMatched` is true is approved with cause `trusted`. Every 10th such sequence also gets a `spot_check` item. Any other draft waits, as today. `FactsMatched` stays false until CO-060 fills it, so nothing auto-sends before then.
4. **A spot check edited or rejected** returns the campaign to `review_all`. A rejected spot check also stops that enrolment (`spot_check_rejected`).
5. **Changing a campaign's steps or variants** in `campaign.Save` returns it to `review_all`.
6. **Email no longer reads `auto_mode`**; trust replaces it. Nothing approves an email reply automatically.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Replies always wait (invariant 17).
- Every branch is tested.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestTwentyUneditedMakeTrusted`
- [ ] `TestEditResetsStreak`
- [ ] `TestTrustedWithoutFactsMatchedWaits`
- [ ] `TestEveryTenthGetsSpotCheck`
- [ ] `TestEditedSpotCheckReturnsToReviewAll`
- [ ] `TestRepliesAlwaysWait`
- [ ] `TestStepChangeReturnsToReviewAll`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
