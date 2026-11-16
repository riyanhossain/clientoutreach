---
id: CO-029
title: Screens show the cap safety enforces
milestone: R1
wave: 7
priority: P1
size: S
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-012, CO-022, CO-024]
owns: [internal/safety/caps.go, internal/safety/caps_test.go, internal/web/overview*.go, internal/web/channels*.go]
---

## Context
During the email ramp, `safety` enforces a lower first-contact cap than the configured one. The Overview cap cell (CO-022) shows `settings.CapFor`, which overstates allowed sends in the owner's first weeks live. The Channels screen (CO-024) copies safety's unexported ramp formula (`rampCap`), which can drift from what the guard enforces. Follow-up #72. Read [architecture §3.1 `safety`](../architecture.md#31-exported-interfaces).

## Target
`internal/safety/caps.go`, `internal/web/overview.go`, `internal/web/channels.go`.

## Change
1. **`func (g *Guard) EffectiveCap(ctx context.Context, channel, action string) (limit int, ramping bool, err error)`**: today's cap exactly as `Authorize` and `Begin` enforce it, including the email ramp. It's computed by the same code they use; refactor so all three share one function, with no second formula.
2. **Overview:** the cap cell uses `Guard.EffectiveCap`.
3. **Channels:** remove the copied ramp formula and use `Guard.EffectiveCap`. While `ramping` is true, show "Ramping up: N of M per day" (N effective, M configured); afterwards show the cap alone.

## Interfaces
- **Consumes:** `safety.Guard`, `settings.Store.CapFor`.
- **Produces:** `(*safety.Guard).EffectiveCap`.

## Constraints
- No ramp or cap arithmetic outside `internal/safety`.
- `Authorize` and `Begin` change only in that `email/first_contact` is now `min(ramp, CapFor)` (PM decision, 2026-11-16).

## Ownership
May edit `internal/safety/caps.go` and its test, and `internal/web/overview*.go` and `internal/web/channels*.go`.

## Acceptance
- [ ] `TestEffectiveCapDuringRampMatchesAuthorize`: on a ramp day, `EffectiveCap` equals the number of sends `Authorize` allows before refusing with the cap reason.
- [ ] `TestEffectiveCapAfterRampIsConfiguredCap`.
- [ ] `TestOverviewShowsEffectiveCapDuringRamp` and `TestChannelsShowsEffectiveCapDuringRamp`.
- [ ] `grep` evidence in the PR that no ramp formula remains in `internal/web`.
- [ ] `make verify` passes.

## References
Follow-up #72 · CO-012 · CO-022 #71 · CO-024 #78
