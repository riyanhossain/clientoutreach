---
id: CO-065
title: Messages carry their mailbox; the pool saves each inbox cursor
milestone: R3
wave: 20
priority: P0
size: S
area: email
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-049]
owns: [internal/message/store.go, internal/message/store_test.go, internal/pool/cursor.go, internal/pool/cursor_test.go]
---

## Context
An additive interface micro-task (pm-playbook §8). CO-058 stamps every message of an enrolment with its mailbox. CO-059 stores each inbound reply with the mailbox it arrived at, and reads each mailbox from its own cursor. `messages.mailbox_id` and `mailboxes.inbox_cursor_at` exist (migration 0002), but `message.Message` has no field for the first, and `pool` has no setter for the second. Both running tasks need these, so they land here first. Names and rules: architecture-fleet §13.

## Change
1. **`message.Message.MailboxID int64`**: stored in `messages.mailbox_id`, with 0 stored as NULL and NULL read as 0, in every insert, update and scan the message store does. No other behaviour changes.
2. **`pool.SetInboxCursor(ctx, id int64, at time.Time) error`**, in a new file `internal/pool/cursor.go`: it sets `mailboxes.inbox_cursor_at`, and an unknown id is an error. `pool.Mailbox` already carries the cursor for reading.

## Interfaces
- **Produces:** `message.Message.MailboxID`, `pool.SetInboxCursor`.

## Constraints
- Additive only. Every existing message and pool test passes unchanged.
- No migration (the columns exist).

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] `TestMessageMailboxIDRoundTrips`, with 0 stored as NULL.
- [ ] `TestSetInboxCursor`, and an unknown id is refused.
- [ ] `make verify` is green.

## References
architecture-fleet §13.1 · Orca msg_47f6a1316dc8 (CO-059)
