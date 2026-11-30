---
id: CO-101
title: Postiz reports back: outcomes and stopped networks
milestone: R5
wave: 32
priority: P0
size: M
area: posts
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-092, CO-095, CO-098]
owns: [internal/posts/check*.go]
---

## Context
Postiz accepts a post and publishes it a moment later, inside its own workflow. So whether a post went live, and where, is learned afterwards. A network whose account Postiz can no longer use, or whose post failed, stops until the owner resumes it (invariant R5-5, the publishing form of stop-on-challenge). Postiz's answers are untrusted text. Names and rules: architecture-fleet §15.5.

## Target
`internal/posts/check.go` (with tests), and the job's wiring.

## Change
1. **`posts.NewChecker` and `(*Checker).Check`**, run by the job `posts.check` every 15 minutes, only when `publishers` exist.
2. **For each `Outstanding` target**, `Publisher.Outcome`:
   - `published`: `MarkPublished` with the link (http or https only, bounded length; anything else is stored without a link);
   - `failed`: `MarkFailed` with Postiz's error (bounded), and stop the network (`publish_failed`);
   - `pending` for more than 24 hours: the same as `failed`.
   - An error reading the outcome changes nothing; the next run asks again.
3. **For each network in `publish_networks`**, `Publisher.Health`: `stopped` stops the network (`reconnect_needed`).
4. **Stopping** uses `Guard.StopChannel` with one `channel_stopped` alert that says, in plain words, what to do. A network already stopped isn't alerted again. Only the owner's Resume on Channels starts it again.
5. Register the handler and the schedule in `internal/app/wire.go`, with the `publishers` map from CO-098.

## Interfaces
- **Consumes:**
  - `channel.Publisher.Outcome` and `Health` (CO-092);
  - `posts.Service.Outstanding`, `MarkPublished` and `MarkFailed` (CO-095);
  - the `publishers` map (CO-098);
  - `settings.Store.PublishNetworks` (CO-091);
  - `Guard.StopChannel`, `Guard.ChannelState`, `notify.Notifier` and `jobs.Queue` (existing).
- **Produces:** `posts.NewChecker`, `posts.Checker.Check`, the job `posts.check`, and the stop reasons `reconnect_needed` and `publish_failed`.

## Constraints
- Nothing here hands a post over or retries one.
- No resume without the owner.
- Never contact a real person or a live account; tests use the fake Postiz.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPublishedOutcomeStoresTheLink`
- [ ] `TestUnsafeLinkIsNotStored`
- [ ] `TestFailedOutcomeStopsThatNetworkOnly`
- [ ] `TestPendingForADayCountsAsFailed`
- [ ] `TestAccountNeedingSignInStopsNetworkAndAlertsOnce`
- [ ] `TestCheckNeverResumesANetwork`
- [ ] `make verify` is green.

## References
PRD-v2 §11 and §17 · architecture §9 · architecture-fleet §10 (invariant 15) and §15
