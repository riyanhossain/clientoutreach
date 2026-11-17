---
id: CO-055
title: Caps, ramp and pacing per mailbox
milestone: R3
wave: 19
priority: P0
size: L
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-049]
owns: [internal/safety/caps*.go, internal/safety/capat*.go, internal/safety/pacing*.go, internal/safety/ledger*.go, internal/safety/guard*.go, internal/safety/mailbox*.go, internal/safety/fixture_test.go, docs/architecture.md]
---

## Context
Version 1's cap, ramp and pacing rules now apply per mailbox (PRD-v2 §9.1), plus a ramp for the whole server that own_server mailboxes share (§9.2). Without this, the volume target can't be met. Names and rules: architecture-fleet §13.

## Change
1. `safety.Send` gains `MailboxID`; `safety.WithPool(p)`; `MailboxCap(ctx, id, action, at)` and `NextSlotFor(ctx, id, action)`.
2. **Per mailbox:** usage, `Begin`'s recheck, the 90-second gap and the next slot all count the mailbox's own `send_ledger` rows. The ramp runs from that mailbox's `ramp_started_at`, set at its first confirmed send, up to its `cap_per_day`, using `dailyCap` as the one formula.
3. **Refusals:** a paused or removed mailbox refuses with `mailbox_paused`; one that isn't Ready refuses with `mailbox_not_ready`.
4. **The server-wide ramp** for own_server first contacts (architecture-fleet §13.3; 20 a day up to 300 over 42 days, counted from the first own_server send) refuses with `server_cap` and a retry at the next local day.
5. **`EffectiveCap` and `EffectiveCapAt`** return the sum over sendable mailboxes.
6. **Action `preflight_test`**: allowed only to an address that belongs to no lead and isn't suppressed; outside the caps; at most one per domain per hour; recorded in the ledger.
7. Add the new reasons and `preflight_test` to the guard's documented lists in `docs/architecture.md`.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- A pool of one gives exactly version 1's answers; every version 1 safety test passes unchanged.
- Never weaken an invariant; every branch is tested.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestEachMailboxOwnCapAndRamp`
- [ ] `TestPoolOfOneMatchesVersionOne`
- [ ] `TestServerRampBoundsOwnServer`
- [ ] `TestPausedMailboxRefused`
- [ ] `TestWaitsForPreflight`
- [ ] `TestBeginRechecksMailboxGap`
- [ ] `TestPreflightTestOnlyToANonLeadAddress`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
