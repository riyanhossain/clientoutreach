---
id: CO-034
title: The safety guard asks the fleet before every send
milestone: R2
wave: 10
priority: P0
size: M
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-031, CO-033]
owns: [internal/safety/**, internal/app/fleet.go, internal/app/fleet_test.go, internal/sequence/send.go, internal/sequence/refused_test.go, docs/architecture.md]
---

## Context
With several bots, a bot's own do-not-contact list is no longer enough. Before any message goes out, the bot must get the fleet's answer, and if it cannot get one it must not send ([architecture-fleet §9](../architecture-fleet.md#9-how-a-send-changes), invariant 9). This is the change that makes the shared rules real. Read architecture §9 invariants 1 to 3 as well.

## Target
`internal/safety/` (guard, suppression, a new `fleet.go`), `internal/app/fleet.go`.

## Change
1. **An optional fleet in the guard.** Define in `safety`:

   ```go
   type Fleet interface {
       Check(ctx context.Context, r fleetclient.CheckRequest) (fleetclient.CheckResult, error)
       Suppress(ctx context.Context, s fleetclient.Suppression) error
       Claim(ctx context.Context, c fleetclient.Claim) (fleetclient.CheckResult, error)
   }
   func WithFleet(f Fleet) Option
   ```

   With no fleet, every code path behaves exactly as today.
2. **`Authorize`.** After the local suppression check and before the country check, call `Fleet.Check` with the lead's country, name and website domain and the address:
   - `suppressed` → blocked with reason `fleet_suppressed`, and the address is added to the local list (reason `fleet`);
   - `held` → blocked with reason `fleet_held`;
   - `fleetclient.ErrUnreachable` or any other error → blocked with reason `fleet_unreachable` and `RetryAt` five minutes from now.

   Each refusal records `send.blocked` as the other reasons do.
3. **`Begin`** repeats the fleet check inside its own atomic re-check, so a stop request that arrived between `Authorize` and `Begin` still blocks.
4. **`Confirm`** claims the address and the lead's domain (when not free-mail) with the send time. A failed claim is logged and retried by the sync in step 6; it never undoes the send.
5. **`Suppress`** sends `email` and `domain` entries to the fleet after the local write. A failure leaves the entry for the sync.
6. **Sync.** `func (g *Guard) SyncFleet(ctx) error` sends, in id order from `fleet_suppression_cursor`, every local `email` and `domain` suppression not yet sent, advancing the cursor after each success, and claims with `Replied` true every lead that has replied since the last sync. `internal/app/fleet.go` builds the `fleetclient.Client` from `OUTREACH_FLEET_URL`, `OUTREACH_FLEET_TOKEN` and `OUTREACH_BOT_SLOT`, passes it to the guard, and schedules job `fleet.sync` at start and every five minutes. With `OUTREACH_FLEET_URL` unset it does nothing.
7. Add `fleet.sync` to the job table in architecture §5 and the three reasons to the guard's documented reasons, in this PR.

## Interfaces
- **Consumes:** `fleetclient` (CO-033), `config` (CO-031), `jobs.Queue`, `settings.Store` (`fleet_suppression_cursor`).
- **Produces:** `safety.Fleet`, `safety.WithFleet`, `(*Guard).SyncFleet`, block reasons `fleet_suppressed`, `fleet_held`, `fleet_unreachable`, job `fleet.sync`.

## Constraints
- **Fail closed.** No path sends when the fleet is configured and has not answered "allowed" for that message.
- The sequence runner must treat `fleet_unreachable` like the other retry-later reasons and `fleet_suppressed` like `suppressed`. If that needs a change in `internal/sequence`, ask the coordinator; do not edit it here.
- Standalone behaviour and every existing test are unchanged.
- Every new branch is tested; an untested branch is a blocker.

## Ownership
May edit the paths in `owns` and the shared registry files. In `docs/architecture.md` it makes only the additions in step 7.

## Acceptance
- [ ] `TestAuthorizeWithoutFleetIsUnchanged`.
- [ ] `TestFleetSuppressedBlocksAndIsCopiedLocally`.
- [ ] `TestFleetHeldBlocks`.
- [ ] `TestFleetUnreachableBlocksWithRetryInFiveMinutes`.
- [ ] `TestBeginRechecksFleet`: allowed at `Authorize`, suppressed before `Begin` → `Begin` refuses and no ledger row is written.
- [ ] `TestConfirmClaimsAddressAndDomain`; a free-mail domain is not claimed.
- [ ] `TestSuppressReachesFleet`; `TestSuppressWhileFleetDownIsSentBySync`.
- [ ] `TestSyncSendsExistingEntriesInOrderAndAdvancesCursor`; a second run sends nothing.
- [ ] `TestSyncMarksRepliedLeads`.
- [ ] `TestNoFleetConfiguredSchedulesNoSync`.

## References
[architecture-fleet §9, §10](../architecture-fleet.md#9-how-a-send-changes) · [architecture §9](../architecture.md#9-invariants)
