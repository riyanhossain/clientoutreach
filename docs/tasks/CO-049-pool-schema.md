---
id: CO-049
title: Sending pool schema and mailbox register
milestone: R3
wave: 18
priority: P0
size: L
area: email
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-048]
owns: [internal/store/migrations/0002_sending_pool.sql, internal/store/schema_test.go, internal/pool/**, internal/settings/mailbox*.go, internal/settings/mailserver*.go, internal/actionlog/types*.go, internal/web/connections.go, internal/web/fleetconnect.go]
---

## Context
R3 sends from a pool of mailboxes per bot (PRD-v2 §9.1). This task adds the only R3 instance migration and the `pool` register that every other R3 task builds on. Version 1's single mailbox must become a pool of one without losing its ramp history. Names and rules: architecture-fleet §13.

## Change
1. **Migration `0002_sending_pool.sql`**: the tables and columns in architecture-fleet §13.1, with their constraints. `send_ledger.mailbox_id` is indexed with `intent_at`.
2. **`settings`**: `settings.Mailbox` accepts `way` `own_server`, which needs the `mail_server` setting (`settings.MailServer{Host, IPv4}`, new file `mailserver.go`). `cap_per_day` defaults by way (gmail 20, other 20, own_server 30) and accepts 1 to 50.
3. **`pool`**: `New`, `List`, `Get`, `Add`, `Remove`, `Sendable`, `Ready`, `Pause` and `Resume`, as in architecture-fleet §13.2. `Ready` is false for an own_server mailbox until its domain has `dns_ok` and `test_passed_at`. Health (`Record`, `PauseServer`) and preflight come in CO-057.
4. **`pool.Adopt`**, run once at start and idempotent: it creates mailbox 1 from the `mailbox` setting, or from version 1's secrets file when that setting is empty. It copies `ramp_started_at` and `inbox_cursor_at`, and fills `mailbox_id` on existing `messages` and `send_ledger` rows.
5. Add every R3 action type in architecture-fleet §13.2 to `actionlog`. Wire `pool.New` and `Adopt` in `internal/app/wire.go`.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- A bot with one mailbox behaves exactly as version 1; every version 1 test passes unchanged.
- No other task touches a migration while this one is open.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMigration0002AddsPoolTables`
- [ ] `TestAdoptMakesVersionOneMailboxAPoolOfOne` (ramp start, cursor and old rows carried over)
- [ ] `TestAdoptIsIdempotent`
- [ ] `TestSendableExcludesPausedAndUnready`
- [ ] `TestOwnServerNeedsMailServer`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
