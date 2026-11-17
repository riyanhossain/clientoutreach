---
id: CO-062
title: Trust and spot checks on screen
milestone: R3
wave: 20
priority: P0
size: M
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-053, CO-054]
owns: [internal/web/approvals*.go, internal/web/campaigns*.go, internal/web/settings.go, internal/web/settings_test.go, internal/web/templates/approvals/**, internal/web/templates/campaigns/**, internal/web/templates/settings/sending.html]
---

## Context
The owner sees each campaign's trust, sees spot checks as already sent, and can send a campaign back to review all (PRD-v2 §10). Names and rules: architecture-fleet §13.

## Change
1. **Campaign page:** the trust level, the run of unedited approvals, and "Back to review all", as in `design/out/campaign.html` (review all, "14 of 20") and `design/out/campaign-trusted.html` (trusted, "Back to review all").
2. **Approvals:** a spot check is shown as already sent; Edit or Reject explains that it returns the campaign to review all, as in `design/out/approvals.html` (the queue item) and `design/out/approvals-spot-check.html` (the selected spot check).
3. **Sending screen:** remove the email auto-approve switches; trust replaces them. The email first-contact cap row now says it's set per mailbox on Connections, because each mailbox's `cap_per_day` replaces it (architecture-fleet §13.1).

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Nothing on screen can make a reply send without approval.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSpotCheckShownAsAlreadySent`
- [ ] `TestBackToReviewAllButton`
- [ ] `TestStreakShown`
- [ ] `TestNoEmailAutoSwitch`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
