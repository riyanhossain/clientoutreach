---
id: CO-002
title: Database, migrations and schema
milestone: R0
wave: 1
priority: P0
size: L
area: store
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-001]
owns: [internal/store/**]
---

## Context
One SQLite file holds all state. This task opens it, runs migrations, and ships the **whole R0–R1 schema in the first migration**, so no later task in these releases needs a migration ([tasks README rule 3](./README.md#conflict-avoidance-rules-for-parallel-agents)). Every other package depends on these table and column names. Read [architecture §4](../architecture.md#4-database) and [§3.1 `store`](../architecture.md#31-exported-interfaces).

## Target
`internal/store/store.go`, `internal/store/migrate.go`, `internal/store/migrations/0001_init.sql`, `internal/store/storetest/storetest.go`.

## Change
1. **Driver.** A pure-Go SQLite driver (no cgo), so the binary cross-compiles. Check the driver's current documentation for the DSN and pragma syntax and name it in the PR.
2. **`Open`.** Opens the file, sets WAL journal mode, `foreign_keys=ON`, a 5-second busy timeout, then applies pending migrations. Configure the pool so concurrent writers never surface a "database is locked" error to callers.
3. **Migrations.** SQL files embedded with `embed` from `migrations/NNNN_name.sql`, applied in number order, each in its own transaction, recorded in `schema_migrations(version, applied_at)`. Opening a database whose recorded version is higher than the binary's highest migration returns an error and changes nothing.
4. **`0001_init.sql`.** Every table in architecture §4, with exactly those column names, the conventions at the top of §4, and every index and UNIQUE constraint listed.
   - Foreign keys on every column marked FK.
   - Triggers that abort any `UPDATE` or `DELETE` on `actions`, and any `DELETE` on `suppressions`.
   - `CHECK` constraints for the enumerated columns: `jobs.status`, `messages.direction`, `messages.status`, `leads.stage`, `countries.email_mode`, `approval_items.status`, `enrollments.status`, `llm_calls.status`, `actions.result`.
5. **`InTx`.** Commits when `fn` returns nil; rolls back on error or panic, then re-panics.
6. **`Ms` / `FromMs`.** UTC unix milliseconds; `FromMs(0)` is the zero `time.Time` and `Ms` of the zero time is `0`.
7. **`storetest.New`.** A migrated database in `t.TempDir()`, closed by `t.Cleanup`.

## Interfaces
- **Consumes:** `config.Config.DBPath` (the caller passes the path).
- **Produces:** `store.Open`, `store.InTx`, `store.Ms`, `store.FromMs`, `storetest.New`, and the schema in architecture §4.

## Constraints
- Column names, table names and enumerated values match architecture §4 and §6 character for character. If something there looks wrong, `ask`; don't adjust it locally.
- No repositories or business rules here. Other packages write their own SQL.
- After this task merges, `0001_init.sql` is never edited.

## Ownership
May edit `internal/store/**` and the shared registry files.

## Acceptance
- [ ] `TestSchemaMatchesArchitecture`: for each table in §4, `PRAGMA table_info` returns exactly the documented columns (the expected lists live in the test).
- [ ] `TestActionsAreAppendOnly`: `UPDATE actions` and `DELETE FROM actions` both fail.
- [ ] `TestSuppressionsCannotBeDeleted`.
- [ ] `TestUniqueConstraints`: second insert fails for `send_ledger.message_id`, `lead_identities(channel, normalized)`, `jobs.dedupe_key`, `leads(source, source_ref)`, `enrollments(lead_id, campaign_id)` and `suppressions(kind, value)`.
- [ ] `TestForeignKeysEnforced`: inserting a `lead_identities` row for a missing lead fails.
- [ ] `TestCheckConstraintsRejectUnknownValues`: `leads.stage = 'banana'` fails.
- [ ] `TestOpenIsIdempotent`: opening the same file twice applies each migration once.
- [ ] `TestOpenRefusesNewerSchema`.
- [ ] `TestInTxRollsBackOnErrorAndPanic`.
- [ ] `TestConcurrentWritersDoNotFail`: 8 goroutines each insert 200 `settings` rows; no error is returned and 1,600 rows exist.
- [ ] `make verify` is green, including the `GOOS=darwin` build.

## References
[architecture §4](../architecture.md#4-database) · [architecture §6](../architecture.md#6-vocabulary)
