---
id: CO-028
title: Settings changes share a transaction with their action row
milestone: R0
wave: 5
priority: P0
size: S
area: settings
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-004, CO-008]
owns: [internal/settings/settings.go, internal/settings/profile.go, internal/settings/countries.go, internal/settings/*_test.go, internal/web/pause.go, internal/web/pause_test.go]
---

## Context
[Coding standards §5](../engineering/coding-standards.md#5-database) says a state change and its `actionlog` row share one transaction. `settings` doesn't write to the action log (CO-004); the dashboard handlers record `settings.changed`. But `settings.Store` only runs on `*sql.DB`, so CO-008's `POST /pause` sets `paused` and records the action as two separate writes. This task adds the additive API from [architecture §3.1 `settings`](../architecture.md#31-exported-interfaces) and makes pause and resume atomic. CO-009 then uses it for every settings screen. It's D4 because it changes a frozen exported interface (PM playbook §8).

## Target
`internal/settings/settings.go`, `internal/web/pause.go`.

## Change
1. **`WithTx`.** `func (s *Store) WithTx(tx *sql.Tx) *Store` returns a `Store` whose methods (`Get`, `Set`, the typed helpers, `SetProfile`, `SetCountryEmailMode` and the rest) all run on `tx`. The `Store` holds an unexported interface with the `ExecContext`, `QueryContext` and `QueryRowContext` methods, which `*sql.DB` and `*sql.Tx` both satisfy. `New(db)` and every existing signature stay as they are.
2. **Pause and resume.** `POST /pause` and `POST /resume` set `paused` and record `settings.changed` inside one `store.InTx(ctx, deps.DB, …)`, using `deps.Settings.WithTx(tx)` and `actionlog.RecordTx`. Inside the transaction, use only `tx` (the pool has one connection; architecture §3.1 `store`).

## Interfaces
- **Consumes:** `store.InTx`, `actionlog.RecordTx`, `web.Deps.DB`.
- **Produces:** `(*settings.Store).WithTx`.

## Constraints
- No new exported names besides `WithTx`. No SQL in `web`.
- Don't change `countries_seed.go` (CO-025 owns its contents).

## Ownership
May edit `internal/settings/settings.go`, `profile.go`, `countries.go`, the `internal/settings` tests, and `internal/web/pause.go` with its test.

## Acceptance
- [ ] `TestWithTxSetRollsBackWithTransaction`: a `WithTx(tx).Set` inside an `InTx` that returns an error leaves the old value.
- [ ] `TestWithTxSetCommitsWithTransaction`.
- [ ] `TestWithTxSetCountryEmailModeRollsBackWithTransaction`.
- [ ] `TestPauseLeavesSettingUnchangedWhenActionFails`: with a test-only trigger that aborts inserts into `actions`, `POST /pause` returns 500 and `paused` stays false.
- [ ] The existing `settings` and `web` tests still pass unchanged.
- [ ] `make verify` passes.

## References
[coding standards §5](../engineering/coding-standards.md#5-database) · [architecture §3.1](../architecture.md#31-exported-interfaces) · CO-008 PR #40
