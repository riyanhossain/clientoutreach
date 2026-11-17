---
id: CO-114
title: Turn-taking: one lease per environment
milestone: R6
wave: 36
priority: P0
size: M
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-109]
owns: [internal/fleet/lease/**]
---

## Context
R6 is done when two bots share one environment without acting at the same time (PRD-v2 §16). Bots that share an environment take turns, and two never drive one account at once (PRD-v2 §11.3). The fleet enforces it with a lease, not the bots' goodwill (R6-2). This task is that lease, as a small package with no I/O, so its rules can be proven on their own. CO-121 builds the fleet's browser API on it. Names and rules: architecture-fleet §16.4 and §16.8.

## Change
1. **Package `fleet/lease`** with the names in §16.8. A lease id is 16 random bytes in hex (`crypto/rand`). A lease lasts two minutes and is never renewed. A holder that asks again replaces its own lease.
2. **`Acquire`** refuses with `*HeldError` (the holder, and `RetryAt` at the current lease's end) while another holder has the environment, or while an operation runs there.
3. **`Do`** runs `fn` only when `id` is the environment's current, unexpired lease of `holder`, and otherwise returns `ErrLost`. One `fn` runs per environment at a time. An `fn` that has started runs to its end, and no lease is granted until it ends.
4. **`Owner`** waits for the `fn` in progress (bounded by `ctx`), ends any bot's lease, and holds the environment until `release` is called. Bots are refused meanwhile with holder 0 and a `RetryAt` five minutes on. `release` is safe to call twice.
5. **`Release`** of an unknown or ended lease does nothing. **`Current`** reports the holder, for the screens.
6. Environments are independent: a lease on one never blocks another.

## Interfaces
- **Consumes:** `clock.Clock`.
- **Produces:** `lease.Lease`, `lease.HeldError`, `lease.ErrLost`, `lease.New`, and `Manager`'s `Acquire`, `Release`, `Do`, `Owner` and `Current`.

## Constraints
- No I/O, no store and no logging: the caller records events.
- Deterministic tests: `clock.Fake`, channels to order goroutines, no sleeps, run with `-race`.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestOneHolderAtATime`
- [ ] `TestExpiredLeaseIsLost`
- [ ] `TestDoRunsOneOperationPerEnvironment`: many goroutines on two holders never have two `fn`s in flight in one environment.
- [ ] `TestNoLeaseWhileAnOperationRuns`, even after the lease's two minutes have passed.
- [ ] `TestOwnerWaitsForTheOperationThenHolds`
- [ ] `TestReleaseIsIdempotent`
- [ ] `TestEnvironmentsAreIndependent`
- [ ] `make verify` is green.

## References
PRD-v2 §11.3 and §16 · architecture-fleet §16.4 and §16.10 (R6-2)
