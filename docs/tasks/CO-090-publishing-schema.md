---
id: CO-090
title: Social publishing schema
milestone: R5
wave: 30
priority: P0
size: M
area: store
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-089]
owns: [internal/store/migrations/*_social_publishing.sql, internal/store/publishing_test.go, internal/store/schema_test.go]
---

## Context
R5 publishes posts to social networks through Postiz (PRD-v2 §11.1). A post isn't a message to a lead: `messages.lead_id`, `approval_items.lead_id` and `send_ledger.message_id` are all `NOT NULL`. So posts get their own tables, and the send ledger, which "never twice" rests on (invariant 2), must also hold one row per post target. This is the only R5 instance migration, and every other R5 task builds on it. Names and rules: architecture-fleet §15.

## Target
One new migration file in `internal/store/migrations/`, and its tests.

## Change
1. **Pick the number.** Run `ls internal/store/migrations`. The file is `NNNN_social_publishing.sql`, where `NNNN` is the next free number after R4's migrations (`0003` if R4 added none). Never edit a merged migration.
2. **`posts` and `post_targets`**, with the columns, CHECKs, indexes and uniqueness in architecture-fleet §15.2. Tables are `STRICT`, like the rest.
3. **Rebuild `send_ledger`:**
   - `message_id` becomes NULL-able and stays UNIQUE.
   - Add `post_target_id` NULL UNIQUE, referencing `post_targets (id)`.
   - Add a CHECK that exactly one of `message_id` and `post_target_id` is set.
   - Copy every existing row with every column, `mailbox_id` included, and recreate the `(mailbox_id, intent_at)` index.
   - Follow SQLite's documented procedure for changing a table (check the current SQLite documentation). Confirm that no trigger, view or foreign key refers to `send_ledger` before dropping the old table.
   - The migration runs inside `store`'s one transaction per migration.
4. No Go code changes. Every existing row has a `message_id`, so the guard's existing reads keep working until CO-096 teaches it posts.

## Interfaces
- **Consumes:** architecture §4 `send_ledger`, `messages`; architecture-fleet §13.1 `send_ledger.mailbox_id` and its index.
- **Produces:** tables `posts` and `post_targets`; `send_ledger.post_target_id`; a NULL-able `send_ledger.message_id`.

## Constraints
- No other task touches `internal/store/migrations` while this one is open, and no other R5 task adds an instance migration.
- Additive in meaning: every existing store, safety, sequence and e2e test passes unchanged.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMigrationAddsPostTables` (columns, CHECKs, indexes)
- [ ] `TestSendLedgerRebuildKeepsEveryRow` (a database at the previous version with email rows, confirmed, failed and open, keeps them all with their `mailbox_id`, and the index exists)
- [ ] `TestLedgerRowNamesExactlyOneOfMessageOrPostTarget`
- [ ] `TestPostTargetUniquePerPostAndNetwork`
- [ ] `TestPostTargetHasOneLedgerRow`
- [ ] `make verify` is green.

## References
PRD-v2 §11.1 and §16 · architecture §4 and §9 (invariant 2) · architecture-fleet §15.2
