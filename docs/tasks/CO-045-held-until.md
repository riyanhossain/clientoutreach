---
id: CO-045
title: A lapsed hold lets the waiting bot write after all
milestone: R3
wave: 17
priority: P1
size: S
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-039]
owns: [internal/fleetclient/types.go, internal/fleet/contacts.go, internal/fleet/contacts_test.go, internal/fleet/api/api_test.go, internal/safety/fleet.go, internal/safety/fleet_test.go, internal/sequence/refused_test.go, internal/e2e/fleet_test.go, docs/architecture-fleet.md]
---

## Context
Follow-up #150, found by CO-039. When the fleet answers `held`, because another bot wrote to this person within 30 days, bot 2's guard refuses with `fleet_held` and no retry time, so the sequence runner ends that enrolment. A lead is enrolled at most once (`campaign.Enroll`), so bot 2 can never write to that person again, even after the holder's 30 days pass without a reply. The fleet would allow it then (architecture-fleet §6). The sequence runner already reschedules any refusal that carries a retry time, so the fix is for a lapsing hold to say when it lapses.

## Target
`fleetclient.CheckResult`, the fleet store's check, and the guard's fleet answer.

## Change
1. **`fleetclient.CheckResult`** gains `HeldUntil time.Time` (additive). With `Reason` `held`, it is when the hold lapses: the latest `last_at` + 30 days of the holds that apply, when none of those holders' leads replied. It is zero when a holder's lead replied (held for good), and zero for every other answer.
2. **`fleet.Store.Check`** (and `Claim`, which answers with the same result) fills `HeldUntil` from the same rows that decide the hold. No extra write.
3. **The guard** (`internal/safety/fleet.go`): a `held` answer with `HeldUntil` set refuses with `fleet_held` and `RetryAt` = `HeldUntil`. With `HeldUntil` zero, it refuses with no retry time, exactly as today.
4. **The sequence runner is unchanged.** Its existing rule already reschedules a refusal with a retry time and ends the enrolment for `fleet_held` without one. Prove both in `refused_test.go`.
5. **End to end.** Update scenario 2 in `internal/e2e/fleet_test.go` so it runs through bot 2's own sequence:
   - Day 0: refused `fleet_held`, the message rescheduled to the lapse and the enrolment still active.
   - Day 31, no reply: the message is sent.
   - With a reply: the enrolment ends, and nothing is sent at day 90.
6. Record `HeldUntil` in architecture-fleet §4.1 and the §9 sentence about `fleet_held`.

## Interfaces
- **Consumes:** `fleet.Store`, `safety.Decision.RetryAt`.
- **Produces:** `fleetclient.CheckResult.HeldUntil`.

## Constraints
- **Fail closed is unchanged.** The rescheduled message is checked again in full at its new time (`Authorize` and `Begin` both ask the fleet). A hold renewed in the meantime simply reschedules it again.
- No change to the 30-day rule, the claim rules, or any other refusal reason.
- Every new branch in `safety` and `fleet` is tested.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestCheckReportsWhenAHoldLapses`: one hold; the later of two holds (email and domain); a replied hold gives zero.
- [ ] `TestHeldWithLapseRetriesThen`; `TestHeldForGoodEndsTheEnrolment` (safety and sequence).
- [ ] The e2e scenario 2 goes through bot 2's sequence as above, and the rest of the suite still passes.
- [ ] `make verify` is green.

## References
Follow-up #150 · architecture-fleet §6, §9 · CO-034 decision record in architecture-fleet §9.
