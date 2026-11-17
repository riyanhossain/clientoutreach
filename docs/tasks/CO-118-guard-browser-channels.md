---
id: CO-118
title: The guard for browser channels
milestone: R6
wave: 37
priority: P0
size: M
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-112]
owns: [internal/safety/browser*.go, internal/safety/guard.go, internal/safety/guard_test.go, internal/safety/fleet.go, internal/safety/fleet_test.go, internal/safety/suppress.go, internal/safety/suppress_test.go, internal/settings/settings.go, internal/settings/settings_test.go, internal/settings/defaults.go]
---

## Context
Every outbound message goes through `safety.Guard` (invariant 1), browser actions included. On a browser network the guard must check the person, whatever the action's target (a comment's target is a post, not a person). It must refuse contact without a signal (R6-6), ask the fleet about the shared account (R6-7), and share stop requests and claims by handle. These guardrails are not settings (invariant 15). Names and rules: architecture-fleet §9 and §16.7 to §16.9.

## Change
1. **`safety.WithSignals(s)`.** For any channel other than email, the guard finds the lead's `handle` identity on that channel. A lead with none is refused with `no_signal`.
2. **The do-not-contact check** for a browser channel uses the handle and the lead, whatever `Send.To` is.
3. **`no_signal`**, after `suppressed_possible`, when `signals.Allows` is false for the lead, channel, action and target.
4. **The fleet's check** for a browser channel sends `Channel` and the handle as `To`, and maps:
   - `account_stopped` to `fleet_account_stopped` and `account_not_live` to `fleet_account_not_live`, with no retry;
   - `account_cap` to `fleet_account_cap`, retried at the next local day's working window.

   `Begin`'s re-check refuses these as `ErrNotNow`.
5. **Claims and suppressions by handle:**
   - `Confirm` claims the handle (`Channel`, `Handle`) after its commit.
   - `SyncFleet`'s walk claims handles for browser channels' `send.succeeded` and `reply.received` actions.
   - `Suppress` shares `handle` entries with the fleet, including every one made before this change, sent once more from the start (the fleet's `Suppress` is idempotent).
6. **Caps:** the `caps` default gains `linkedin/comment` 10, `linkedin/connect` 10 and `linkedin/message` 15. `CapFor` uses the default for a pair that a stored `caps` value lacks, so an owner who saved caps before R6 gets LinkedIn's.
7. The reasons keep the order in §16.9. Email's path is unchanged.

## Interfaces
- **Consumes:** `signals.Allows` and `signals.Store`; `CheckRequest.Channel`, `Claim.Channel`, `Claim.Handle` and the account reasons (CO-112); `leads` identities; `settings.CapFor`; the existing guard, ledger and fleet sync.
- **Produces:** `safety.WithSignals`; the block reasons `no_signal`, `fleet_account_stopped`, `fleet_account_not_live` and `fleet_account_cap`; LinkedIn's caps defaults; handle claims and shared handle suppressions.

## Constraints
- No weakening of any invariant in architecture §9. An uncertain match still blocks.
- Every existing safety and settings test passes unchanged.
- Untested branches in `safety` are blockers (coding standards §6).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestBrowserSendChecksTheHandleWhateverTheTarget`
- [ ] `TestLeadWithoutAHandleIsNoSignal`
- [ ] `TestNoSignalRefusesEachActionWithoutItsSignal` (table-driven)
- [ ] `TestFleetAccountReasonsMapAndRetry`
- [ ] `TestBeginRecheckRefusesAStoppedAccount`
- [ ] `TestConfirmClaimsTheHandle`
- [ ] `TestHandleSuppressionsReachTheFleetIncludingOldOnes`
- [ ] `TestCapForFallsBackToTheDefaultForLinkedIn`
- [ ] `make verify` is green.

## References
PRD v1 §5.5 and §5.8 · PRD-v2 §6.3, §10 and §11.2 · architecture §9 · architecture-fleet §9, §10 and §16.7–§16.10
