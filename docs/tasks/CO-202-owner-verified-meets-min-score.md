---
id: CO-202
title: A lead the owner marked real meets the campaign's minimum score (micro-task)
milestone: R9
wave: 60
priority: P1
size: S
area: campaign
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-195]
owns: [internal/campaign/jobs.go, internal/campaign/campaign.go, internal/campaign/owner_verified_test.go, internal/verify/verify.go, internal/verify/verify_test.go]
---

## Context
CO-195 (#586) found a silent dead end. A lead with no website is never scored, so its score stays 0. When the owner presses **It's real**, the lead is verified and qualified. But `campaign` keeps only candidates with `Score >= MinScore` (`internal/campaign/jobs.go:306`), so with the default minimum of 50 it is never enrolled or drafted, and nothing tells the owner why.

## Change
1. The owner's verdict counts as meeting the minimum. A qualified lead whose newest verdict is `verified` and `decided_by = 'owner'` is a candidate whatever its score. Every other lead keeps the `Score >= MinScore` rule.
2. Keep it to one small read. Add `(*verify.Service).OwnerVerified(ctx, leadID) (bool, error)`, reading the newest verdict. Hand it to campaign through one option, in the way `WithRecipientCheck` is wired in `internal/app/wire.go`. Or use the same read inside campaign's candidate query, if that is simpler and keeps SQL with the package that owns the concept. Say which in the PR.
3. The guard, the ceiling, Contactable and country rules apply unchanged. This only changes the score filter.

## Constraints
- Touch only the paths in `owns`, plus the one line in `internal/app/wire.go` (a shared registry).
- Never contact a real person or a live account.

## Acceptance
- [ ] `TestOwnerVerifiedLeadMeetsMinScore`: a no-site lead the owner marked real is enrolled by a campaign with a minimum score of 50.
- [ ] `TestAgentVerifiedLowScoreStillFiltered`: a lead verified by the agent, with a score under the minimum, is not enrolled.
- [ ] `make verify` is green.

## References
CO-195 #586 · CO-198 #577 · CO-191 #575
