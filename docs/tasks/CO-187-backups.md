---
id: CO-187
title: Backups: nightly, before a migration, and the do-not-contact list
milestone: R9
wave: 55
priority: P1
size: M
area: store
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-181]
owns: [internal/store/backup*.go, internal/store/migrate*.go, internal/fleet/migrate*.go, internal/auth/migrate*.go, internal/host/**, internal/app/backup*.go, internal/api/suppressions*.go, web/src/routes/account/**, internal/fleet/suppressions_csv.go, internal/fleet/suppressions_csv_test.go]
---

## Context
There are no backups (architecture-web §5 says so). Migrations are forward-only (`internal/store/migrate.go`), so a bad one cannot be undone. The do-not-contact list, which must never be lost, exists only inside the databases.

## Target
Copies inside the data volume: nightly, before each migration, and the do-not-contact list as a plain file the owner can download (architecture-r9 §9.3).

## Change
1. **`store.Backup(ctx, db, dir string, keep int) error`.** It writes a copy with `VACUUM INTO` to a dated file in `dir`, then removes all but the newest `keep`. First confirm from SQLite's current documentation that `VACUUM INTO` is safe on a database in use, and say so in the PR.
2. **Nightly, keeping 7:**
   - each agent's database, by a daily job `system.backup`, into `<data dir>/agents/<id>/backups/`. Its handler lives in `internal/app/backup.go` and is registered in `wire.go`;
   - the registry and the sign-in database, by a daily pass the host runs, into `<data dir>/backups/`.
3. **Before a migration.** When a database that already has a schema version has a migration waiting, a copy is written beside it first, named for the version it holds. The newest 2 are kept. An empty database gets none. The three migrate functions (`store`, `fleet`, `auth`) call one helper in `store`.
4. **The do-not-contact list** is written nightly as `do-not-contact.csv` in `<data dir>/backups/`: every entry of the shared list, with its kind, value, reason and date.
5. **`GET /api/suppressions.csv`** answers the same content, behind `auth.Gate`, and the account screen has a "Download the do-not-contact list" link.

## Interfaces
- **Produces:** `store.Backup`; the job kind `system.backup`; the route `GET /api/suppressions.csv`.
- **Consumes:** `fleet.Store` for the shared list, `clock.Clock`.
- CO-183's migration `0008` depends on step 3.

## Constraints
- Backups stay in the data volume. Nothing is sent anywhere, and no restore button is built: restoring is a runbook step (CO-194).
- Secrets are not copied.
- The CSV holds addresses, so it is served only behind the session, never logged, and never cached by the browser (`Cache-Control: no-store`).
- Backup files are created with mode 0600.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the account screen.
- No migration in this task.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestBackupOpensAndHoldsTheSameRows`.
- [ ] `TestTheEighthNightlyCopyRemovesTheOldest`.
- [ ] `TestAWaitingMigrationCopiesADatabaseThatHoldsData`, for each of the three migrate functions.
- [ ] `TestAnEmptyDatabaseIsMigratedWithoutACopy`.
- [ ] `TestAFailedCopyStopsTheMigration`: the database is untouched.
- [ ] `TestSystemBackupJobWritesTheAgentsCopy`, and `TestHostBacksUpTheRegistryAndSignInDatabases`.
- [ ] `TestSuppressionsCSVHoldsEverySharedEntryAndNeedsASession`: 401 without one.
- [ ] `make verify` is green.

## References
architecture-r9 §9.3, §12 (R9-5) · audit P1-10 · architecture-web §5, §7
