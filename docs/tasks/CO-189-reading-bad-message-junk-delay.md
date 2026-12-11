---
id: CO-189
title: Reading survives a bad message, reads the junk folder and tells a delay from a bounce
milestone: R9
wave: 56
priority: P1
size: M
area: email
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-184]
owns: [internal/channel/email/email.go, internal/channel/email/fetch*.go, internal/channel/email/parse*.go, internal/channel/email/emailtest/emailtest*.go, internal/channel/email/emailtest/imap*.go, internal/inbox/junk_test.go]
---

## Context
Three faults in how the email channel reads a mailbox:
- One message that cannot be parsed fails the whole fetch (`fetch.go`, `fetchInbox`). Reading stops, and so does sending, because every send re-reads the mailbox first.
- Only `INBOX` is read. A reply the server files as spam, a stop request included, is never seen.
- Any delivery report counts as a bounce (`parse.go`). A "delayed" notice therefore suppresses a good address and counts against the mailbox, which matters more now that 3 bounces pause one (CO-186).

## Target
A fetch that skips what it cannot read and says so, reads the junk folder under the same rule as the inbox, and treats only a failed delivery as a bounce (architecture-r9 §7.1, §7.2).

## Change
1. **Skip, don't fail.** A message that cannot be parsed is left out of the result, and the rest are returned. The channel reports it through a new callback, `email.Config.OnUnreadable func(ctx context.Context, mailboxID int64)`, which may be nil. Append to `wire.go` a function that raises one `needs_review` alert naming the mailbox; the alert is de-duplicated while unread, as every alert is. The cursor moves past the skipped message because the inbox advances it from the messages it did receive; add a test that pins that with the fake IMAP server.
2. **The junk folder.** After the inbox, read the folder the server marks with the SPECIAL-USE attribute `\Junk`, when there is one, with the same two-step fetch and the same rule: only messages addressed to that mailbox, since the same date. A server with no such folder is read as today. First confirm the SPECIAL-USE call in the current documentation of the IMAP library in `go.mod`, and say so in the PR.
3. **Delayed is not failed.** A delivery report sets `Bounce` only when its status says the delivery failed (the report's `Action` field is `failed`). A report whose action is `delayed`, `delivered`, `relayed` or `expanded` is not a bounce and is not a reply either: it is dropped at the channel. A message from a mail system with no machine-readable report is treated as today.

## Interfaces
- **Produces:** `email.Config.OnUnreadable`.
- **Consumes:** `channel.Inbound` unchanged. `internal/channel/channel.go` belongs to CO-186: if a field seems needed, `ask`.
- `internal/inbox` belongs to CO-184 and is not touched here.

## Constraints
- The agent reads only its own mail (invariant 8): in the junk folder too, only messages addressed to the mailbox are fetched in full.
- The mailbox is opened read-only, as today. Nothing is moved, flagged or deleted.
- Log lines hold no address and no message text at Info level.
- No new dependency. No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestOneUnparseableMessageAmongThreeLeavesTwo`, and `OnUnreadable` is called once.
- [ ] `TestTheCursorMovesPastASkippedMessage`.
- [ ] `TestAStopFiledAsJunkIsFetched`: with CO-184 merged, a header unsubscribe in the junk folder suppresses the lead.
- [ ] `TestAJunkMessageAddressedToSomeoneElseIsNeverFetchedInFull`.
- [ ] `TestAServerWithNoJunkFolderIsReadAsBefore`.
- [ ] `TestADelayedReportIsNotABounce`, and `TestAFailedReportIsABounce`.
- [ ] `TestAMailSystemMessageWithNoReportIsStillABounce`.
- [ ] `make verify` is green.

## References
architecture-r9 §7.1, §7.2, §12 (invariant 8, R9-2) · audit P1-12 and the P2 items on delayed reports and the inbox-only read · RFC 3464 (the Action field) · RFC 6154 (SPECIAL-USE)
