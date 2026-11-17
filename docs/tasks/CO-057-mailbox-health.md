---
id: CO-057
title: Mailbox health, pauses and preflight
milestone: R3
wave: 19
priority: P0
size: M
area: email
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-049, CO-050]
owns: [internal/pool/health*.go, internal/pool/preflight*.go, internal/pool/server*.go, internal/pool/pause.go]
---

## Context
A mailbox pauses itself, and the owner is told, when its bounces, stop requests or refusals cross the limits the owner approved (PRD-v2 §9.3). An own_server mailbox may not send until its domain passes preflight (§9.2). Names and rules: architecture-fleet §13.

## Change
1. **`pool.Record(ctx, Event)`**, in one transaction: it appends to `mailbox_events` and checks the health rules in architecture-fleet §13.3 over the window from the later of 7 days ago and the last resume. A pause sets `status`, `pause_reason` and `paused_at`, records `mailbox.paused`, notifies the owner, and returns the reason.
2. **`PauseServer(ctx, reason)`** pauses every own_server mailbox.
3. **`HandlePreflight`** (job `mailbox.preflight {domain}`) runs `mailcheck.Domain` and stores the result in `mail_domains`. `RecordTestSent` and `ConfirmTest` set `test_sent_at` and `test_passed_at`.
4. **`HandleServerCheck`** (job `mailserver.check`, daily while an own_server mailbox exists) runs `mailcheck.Blocklists`: `listed` calls `PauseServer(blocklisted)`; `unknown` is shown and pauses nothing.
5. Register the two jobs in `internal/app/wire.go`.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Only `Resume` lifts a pause (invariant 16).
- Every threshold edge is tested.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestFiveBouncesOverFivePercentPause`
- [ ] `TestFourBouncesNeverPause`
- [ ] `TestStopsOverThreePercentPause`
- [ ] `TestAnyRefusalPauses`
- [ ] `TestRefusalNamingServerPausesAllOwnServer`
- [ ] `TestWindowStartsAtResume`
- [ ] `TestUnknownBlocklistPausesNothing`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
