---
id: CO-067
title: Stop requests count people, and a stop pause always returns trust to review all
milestone: R3
wave: 21
priority: P0
size: S
area: inbox
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-059]
owns: [internal/inbox/health.go, internal/inbox/health_test.go, internal/inbox/fixture_test.go, internal/pool/health.go, internal/pool/health_test.go]
---

## Context
Found by the security review on CO-059 (#212), after it merged.
- **(a) Messages, not people.** `recordStop` records a stop event for every stop message, so one lead who sends five unsubscribe replies counts as five stops and can pause the mailbox. PRD-v2 §9.3 counts **people** who asked to stop.
- **(b) A retry can skip `ReviewAll`.** If `approval.ReviewAll` fails after `pool.Record` has committed the pause, the classify retry finds the event already recorded and never calls `ReviewAll`. Campaigns then stay trusted (sending without the owner) after a pause for stop requests, which goes against invariant 18's intent and architecture-fleet §13.3.

## Target
`internal/inbox/health.go` (`recordStop`).

## Change
1. **Count people.** Inside `pool.Record`'s own transaction, a `stop` event is skipped when that mailbox already has a `stop` event from a message with the same lead. The database has one connection and the job runner handles several jobs at once, so only a check inside `Record` is atomic.
2. **Always return trust.** Whenever the mailbox is paused for `stop_requests` after handling a stop, including when the event was already recorded by an earlier attempt, call `approval.ReviewAll` (it's idempotent), so a retry always completes it.

## Interfaces
None new.

## Constraints
- No change to the thresholds or to bounce and refusal handling.
- Every new branch is tested.

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] `TestRepeatedStopsFromOneLeadCountOnce`: five stop replies from one lead record one event and don't pause.
- [ ] `TestFiveStopsFromFivePeoplePause` (still pauses at the PRD threshold).
- [ ] `TestReviewAllRunsOnRetryAfterAPause`: `ReviewAll` fails once after the pause commits; the retry calls it and the campaigns end at review all.
- [ ] `make verify` is green.

## References
PRD-v2 §9.3 · architecture-fleet §13.3 · PR #212
