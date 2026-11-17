---
id: CO-059
title: The inbox reads every mailbox and feeds health
milestone: R3
wave: 20
priority: P0
size: M
area: inbox
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-054, CO-056, CO-057]
owns: [internal/inbox/**]
---

## Context
Replies are read from every mailbox in the pool (PRD-v2 §9.1), and what arrives (bounces, stop requests, refusals) is what mailbox health counts (§9.3). Names and rules: architecture-fleet §13.

## Change
1. Poll every mailbox that isn't removed, each with its own `inbox_cursor_at` and the same 24-hour overlap.
2. **A bounce** does what it does today, plus `pool.Record` of a `bounce` against the mailbox that sent it. With `Inbound.Refused`, record a `refusal`, with `NamesServer` when `RefusedIPs` contains `mail_server.IPv4`.
3. **A stop request** also records `stop`. When that pauses the mailbox for `stop_requests`, call `approval.ReviewAll`.
4. A reply draft uses the mailbox the inbound message arrived at (until then CO-058 falls back to the lead's latest sent message's mailbox).
5. **`RefreshMailbox(ctx, id)`** in `refreshmailbox.go`: CO-058 adds it delegating to `Refresh`. Rewrite it to read only that mailbox with its own cursor. On a rebase conflict, keep your version.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- One mailbox failing to connect doesn't stop the others being read.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestRepliesReadFromEveryMailbox`
- [ ] `TestEachMailboxOwnCursor`
- [ ] `TestBounceCountsAgainstSender`
- [ ] `TestRefusalNamingServerIsMarked`
- [ ] `TestStopPauseReturnsReviewAll`
- [ ] `TestReplyDraftUsesArrivalMailbox`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
