---
id: CO-111
title: Fleet schema for environments, accounts and shared caps
milestone: R6
wave: 36
priority: P0
size: L
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-109]
owns: [internal/fleet/migrations/*_browser_channels.sql, internal/fleet/schema_test.go, internal/fleet/environments*.go, internal/fleet/accounts*.go, internal/fleet/acts*.go, internal/fleet/holder*.go, internal/fleet/bots.go, internal/fleet/bots_test.go]
---

## Context
The fleet keeps R6's shared state: the environments, which bot uses which, the accounts signed in within each, and the per-account counts that make shared caps hold (PRD-v2 §11.3). This is the only R6 fleet migration, and every fleet-side R6 task builds on it. It also lets the shared do-not-contact list and contact register hold a person's handle, which CO-117 puts to use. Names and rules: architecture-fleet §16.3, §16.5 and §16.8.

## Change
1. **Migration `NNNN_browser_channels.sql`**, numbered after the last merged fleet migration: the tables and columns in §16.8, and `bots.env_slot`. Rebuild `suppressions` and `contacts` so that `kind` also allows `handle`, keeping every row, every id, the UNIQUE constraints, and both suppression triggers (invariant 10).
2. **Environments:** `fleet.Environment` and the store methods in §16.8. `FreeEnvironmentSlot` returns the lowest empty or archived slot. `ArchiveEnvironment` returns `ErrInUse` while an active bot uses it. `UseEnvironment` sets `bots.env_slot` (0 clears it), and `EnvironmentOf` reads it. `Bots` and `Bot` fill `Bot.EnvSlot`, and `SaveBot` leaves `env_slot` as it is.
3. **Accounts:** `AddAccount` creates a `signed_out` account and refuses one without the terms time (`ErrInvalid`). `SetAccountState` allows only the moves in §16.3, stamps the matching time column, and keeps the stop reason.
4. **Acts and reads:** `BeginAct`, in one transaction:
   - a message already done returns its first row and `done`;
   - the account must be `live` (`ErrNotLive`);
   - today's rows that didn't fail, for that environment, network and action, are counted against `AccountCap` with the account's `live_at` (`ErrAccountCap`);
   - then the intent row is written, or a failed row is reused.

   Also add `EndAct`, and `CountRead` (`ErrReadLimit`). `AccountCap` and `ReadLimit` use the figures in §16.5; an unknown network, action or kind gets 0. Days are the fleet's local day.
5. **`Holder(kind, value)`:** the contact register's current holder, for the fleet's inbox filter (R6-3).
6. **Events**, each in the same transaction as its change: `environment.created`, `environment.archived`, `environment.used`, `account.added`, `account.signed_in`, `account.live`, `account.stopped`. No handle, address, URL or text in any detail.

## Interfaces
- **Consumes:** `fleet.Store`, `fleet.ErrInvalid`, `recordEvent`, `clock.Clock`, the existing `bots`, `suppressions` and `contacts` tables.
- **Produces:** the fleet migration; `fleet.Environment`, `fleet.Account`, `fleet.Act`, `Bot.EnvSlot`; `ErrInUse`, `ErrNotLive`, `ErrAccountCap`, `ErrReadLimit`; the store methods in §16.8 (`Environments` to `Holder`); `AccountCap`, `ReadLimit`; the events above.

## Constraints
- Additive. Every existing fleet test passes unchanged, and email's check and claim behave exactly as before.
- No other task touches `internal/fleet/migrations` while this one is open.
- Shared lists only grow: the rebuild never drops, edits or renumbers a row.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMigrationAddsBrowserTables`
- [ ] `TestRebuildKeepsEverySuppressionAndContact`: rows and ids survive, and updating or deleting a suppression is still refused.
- [ ] `TestHandleIsAKindOfBothLists`
- [ ] `TestEnvironmentSlotsAndArchive`: the lowest free slot, and archiving is refused while an active bot uses the environment.
- [ ] `TestSaveBotKeepsEnvSlot`
- [ ] `TestAccountMovesOnlyAlongStates` (table-driven over every pair of states)
- [ ] `TestBeginActIsOncePerMessage`: a done act returns its first result; a failed one may act again.
- [ ] `TestAccountCapCountsEveryBotAndRamps`: two slots share one count; 2 a day rising to the cap over 14 days.
- [ ] `TestReadLimit`
- [ ] `make verify` is green.

## References
PRD-v2 §6.3 and §11.3 · architecture-fleet §5, §10 and §16.3–§16.8
