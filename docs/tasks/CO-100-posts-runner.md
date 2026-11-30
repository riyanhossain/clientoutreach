---
id: CO-100
title: Posts go out through the guard
milestone: R5
wave: 32
priority: P0
size: M
area: posts
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-092, CO-095, CO-096, CO-098, CO-106]
owns: [internal/posts/runner*.go]
---

## Context
This is the only code that hands a post to a public network, and a published post can't be recalled. Every hand-off takes invariant 1's path (invariant R5-3). It happens only at the post's time, to publish now (R5-4). A post is checked again just before it goes (R5-2). Names and rules: architecture-fleet §15.5.

## Target
`internal/posts/runner.go` (with tests), and the job's wiring.

## Change
1. **`posts.NewRunner` and `(*Runner).Tick`**, run by the job `posts.tick` every 5 minutes, only when `publishers` exist.
2. **For each `Due` target**, oldest first, at most one per network per tick:
   1. `Validate` the post again with today's identity and networks. A post that now fails is cancelled, never handed over.
   2. `Guard.Authorize` with channel = network, action `post`, `PostTargetID` and `To` = the network's name. A refusal leaves the target waiting.
   3. `Guard.Begin`. `ErrAlreadySent` and `ErrNotNow` leave it as it is.
   4. `Publisher.Publish`.
   5. On success: `Guard.Confirm` with Postiz's id, then `MarkHandedOver`.
   6. On `channel.ErrNotSent`: `Guard.Fail`, `MarkFailed`, and stop the network (`Guard.StopChannel`, reason `publish_refused`) with one `channel_stopped` alert.
   7. On any other error: nothing more. The ledger row stays open, Channels shows it, and it is never retried.
3. A due target whose network isn't in `publish_networks` any more, or has no publisher, is marked failed (`MarkFailed`, "This bot no longer posts there") and never handed over.
4. Register the handler and the schedule in `internal/app/wire.go`, with the `publishers` map from CO-098.

## Interfaces
- **Consumes:**
  - `channel.Publisher` and `channel.ErrNotSent` (CO-092);
  - `posts.Service` (`Due`, `Get`, `MarkHandedOver`, `MarkFailed`, `Cancel`) and `posts.Validate` (CO-095), with `settings.Store.PublishNetworks` and `Profile`;
  - `safety.Send.PostTargetID` and the guard's post path (CO-096);
  - the `publishers` map in `wire.go` (CO-098);
  - `Guard.StopChannel`, `notify.Notifier` and `jobs.Queue` (existing).
- **Produces:** `posts.NewRunner`, `posts.Runner.Tick`, the job `posts.tick`.

## Constraints
- No package calls a `Publisher` another way (invariant 1, R5-3).
- A draft, a rejected post or a post with a problem never reaches a publisher.
- Untested branches here are blockers.
- Never contact a real person or a live account; tests use the fake Postiz.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestApprovedPostGoesToEachNetworkOnce`
- [ ] `TestDraftOrRejectedPostIsNeverHandedOver`
- [ ] `TestPostThatNowFailsTheRulesIsCancelled`
- [ ] `TestUnknownOutcomeIsNeverRetried`
- [ ] `TestRefusalStopsThatNetworkOnly`
- [ ] `TestPausedBotHandsOverNothing`
- [ ] `TestNothingGoesOutBeforeItsTimeOrAfterItsWeek`
- [ ] `TestHandOffIsAlwaysTypeNow` (the fake records no future date)
- [ ] `make verify` is green.

## References
PRD-v2 §10 and §11.1 · architecture §9 (invariants 1 and 2) · architecture-fleet §15
