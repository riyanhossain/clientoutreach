---
id: CO-206
title: A copy of each sent email in the Sent folder
milestone: R10
wave: 62
priority: P0
size: M
area: email
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-207]
owns: [internal/channel/email/send.go, internal/channel/email/email.go, internal/channel/email/sentcopy.go, internal/channel/email/sentcopy_test.go, internal/channel/email/helpers_test.go, internal/channel/email/emailtest/**, internal/app/sentcopy_test.go]
---

## Context
The PM tested the owner's own mail server: a message submitted over SMTP is not saved to the Sent folder. So the owner cannot see, in their mail program, what the agent sent from a mailbox. Gmail saves its own sent mail, and a second copy there would be a duplicate.

What the code does today:
- `(*email.Channel).Send` (`internal/channel/email/send.go`) composes the message, submits it over SMTP and returns its Message-ID. It never opens IMAP.
- Reading opens mailboxes read-only (`examineAndSearch`). The folder marked `\Sent` is already read, headers only, for the owner's hand-sent answers, and a message with the agent's own Message-ID is skipped there (`isOwnSend`).
- A pool mailbox has a way: `gmail`, `other` or `own_server` (`pool.Mailbox.Way`).

## Target
After a successful submit from a mailbox that is not Gmail, the email channel saves the same bytes to that mailbox's Sent folder, and nothing about the send depends on it (architecture-r10 §7).

## Change
1. **When.** After `submit` returns nil, for a pool mailbox whose way is `own_server` or `other`. Never for `gmail`. Never after a failed or unknown submit. Never without a pool (version 1's file mailbox).
2. **What.** Sign in over IMAP with that mailbox's own login, find the folder the server marks `\Sent` (`imap.MailboxAttrSent`), or, when none is marked, the folder named "Sent", and `APPEND` the exact bytes that were submitted, with the `\Seen` flag and the message's date. Put this in `sentcopy.go`.
3. **It never changes the send.** `Send` returns the same Message-ID and a nil error whether the copy was saved or not. A failure (no sign-in, no Sent folder, a refused `APPEND`, a timeout) is logged once at warning level with the mailbox's ID and the error, and reported through the callback below. It is never retried, as a copy or as a send.
4. **Its own deadline.** The copy runs under a deadline of 15 seconds of its own, so a slow IMAP server cannot keep a sent message unconfirmed in the ledger for long.
5. **The callback.** `email.Config.OnSentCopyFailed func(ctx context.Context, mailboxID int64)`, beside `OnUnreadable`. Nil means no report.
6. **The alert** (`internal/app/wire.go`, a shared registry). Set `emailConfig.OnSentCopyFailed` beside `OnUnreadable`, with a function that raises `notify.AlertDaily` with the kind `needs_review`, the title "Sent mail from <the mailbox's address> could not be saved to its Sent folder", and a body that says the email itself went out and where to look: the mailbox's Sent folder on its server. `AlertDaily` keeps it to one a day for each mailbox.
7. **The fake** (`emailtest`). `(*Servers).SentFolder(address)` returns the messages in that mailbox's Sent folder, each with its bytes and whether it is marked seen. `(*Servers).RefuseAppend()` makes the next `APPEND` fail. The fake refuses an `APPEND` to any folder but Sent, as it refuses a read-write `SELECT` today.

## Interfaces
- **Produces:** `email.Config.OnSentCopyFailed`; `(*emailtest.Servers).SentFolder`, `.RefuseAppend`.
- **Consumes:** `(*notify.Notifier).AlertDaily` (CO-207); `pool.Service.Get` for the mailbox's way and address.
- CO-211 reads `SentFolder` after a send from an `own_server` mailbox.

## Constraints
- **A copy is not a send** (R10-2). It opens no SMTP connection, writes no `send_ledger` row, counts against no cap and never reaches `safety.Guard`: it goes only to the owner's own mailbox. `internal/sequence` does not change.
- **Reading stays read-only** (invariant 8). The one write is this `APPEND`. No `SELECT` without `ReadOnly`, no flag change, no move, no delete, and no `APPEND` to any folder but Sent.
- **The copy is never taken for the owner's answer.** `fetchSentHeaders` must keep skipping it; pin that with a test, and do not change `fetch.go`.
- The warning and the alert hold no recipient, no subject and no text.
- The mailbox's password is used only for its own login and server, as `mailbox()` already ensures.
- Check the current `go-imap/v2` documentation for `APPEND` before writing the client code; the library is already a dependency, and no new one is added.
- Untested branches in `channel/email` are blockers.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process SMTP and IMAP servers; no test reads a real mailbox.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestASendFromAnOwnServerMailboxIsCopiedToSent`: the Sent folder holds one message whose bytes equal what the SMTP server received, marked seen. A table with `other` as well.
- [ ] `TestASendFromAGmailMailboxIsNotCopied`, and `TestVersion1sFileMailboxIsNotCopied`.
- [ ] `TestAFailedOrUnknownSubmitIsNotCopied`: a refused recipient, and a connection lost after the data.
- [ ] `TestARefusedCopyLeavesTheSendSucceeded`: `Send` returns the Message-ID and nil, `OnSentCopyFailed` is told once with the mailbox's ID, and the SMTP server received the message exactly once.
- [ ] `TestACopyWithNoSentFolderIsReportedNotRetried`, and `TestASlowCopyGivesUpAfterItsDeadline`.
- [ ] `TestTheCopyGoesToTheFolderMarkedSentWhateverItsName`, and `TestWithNoMarkedFolderTheCopyGoesToSent`.
- [ ] `TestASentCopyIsNotReadAsTheOwnersAnswer`: a fetch after the copy returns no message marked `FromOwner`.
- [ ] `TestTheFakeRefusesAnAppendOutsideSent`.
- [ ] `TestACopyFailureRaisesOneAlertADayForItsMailbox`, in `internal/app/sentcopy_test.go`: through the wired callback, two failures in a day raise one alert naming the mailbox, with no recipient in it.
- [ ] The PR says which `go-imap/v2` page was read, and when.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 4), §7, §11 (invariants 1, 2, 8, R10-2) · architecture §9 (invariant 8) · architecture-r9 §7.2 · CO-189 · CO-207
