---
id: CO-056
title: The email channel sends and reads per mailbox
milestone: R3
wave: 19
priority: P0
size: L
area: email
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-049, CO-051]
owns: [internal/channel/email/email.go, internal/channel/email/send.go, internal/channel/email/fetch.go, internal/channel/email/email_test.go, internal/channel/email/send_test.go, internal/channel/email/fetch_test.go, internal/channel/email/connection_test.go, internal/channel/email/helpers_test.go, internal/channel/email/emailtest/**]
---

## Context
Today the channel has one mailbox, read from the `mailbox` setting or version 1's file. With the pool, each send uses the mailbox it's stamped with, and replies are read from every mailbox (PRD-v2 §9.1). Names and rules: architecture-fleet §13.

## Change
1. `email.Config.Pool`. `Send` uses `Outbound.MailboxID`'s address for the From line, the envelope, the Message-ID domain and List-Unsubscribe, with that mailbox's login and the password `mailbox:<address>` from the store. Version 1's file is a fallback for mailbox 1 only.
2. **`FetchMailbox(ctx, id, since)`** reads only that mailbox and keeps only mail addressed to it (invariant 8 as reworded); each `Inbound` carries `MailboxID`.
3. **`SendTest(ctx, id, to)`** sends one plain preflight message through the guard's `preflight_test` action.
4. **`emailtest`** can hold several mailboxes on one fake server, each with its own login.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- A password goes only to its own mailbox's server (architecture-fleet §8.1).
- No real mail server, ever: `emailtest` only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSendUsesMailboxAddressAndLogin`
- [ ] `TestFetchMailboxReadsOnlyItsAddress`
- [ ] `TestPasswordOnlyToItsMailbox`
- [ ] `TestSendTestGoesThroughTheGuard`
- [ ] `TestFakeServerHoldsThreeMailboxes`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
