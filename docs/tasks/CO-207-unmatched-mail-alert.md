---
id: CO-207
title: Mail that matches no lead raises one alert a day
milestone: R10
wave: 61
priority: P1
size: S
area: inbox
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-202]
owns: [internal/inbox/poll.go, internal/inbox/poll_test.go, internal/inbox/unmatched_test.go, internal/notify/notify.go, internal/notify/notify_test.go]
---

## Context
`inbox.unmatched` (`internal/inbox/poll.go`) handles a fetched message that belongs to no lead. A delivery report and an unsubscribe each raise an alert (CO-184, CO-189). Anything else is dropped silently: "Anything else is not ours and is left alone." So when a prospect answers from another address, or a colleague of theirs writes in, the owner never hears of it.

Two facts shape the fix:
- `notify.Alert` skips an alert while an unread one with the same kind, lead and title exists. Once the owner reads it, the same condition raises it again.
- A message that matches no lead is not stored, and every read repeats the day before the mailbox's cursor (`overlap`). So the same message is fetched again on later reads.

## Target
One `needs_review` alert a day for each mailbox that received mail matching no lead, with a count and nothing from the mail (architecture-r10 §8).

## Change
1. **`(*notify.Notifier).AlertDaily(ctx, kind, title, body) error`.** It is `Alert` for an alert with no lead, except that it also does nothing when an alert with the same kind and title was stored in the last 24 hours, read or not. The check and the insert stay one statement, as in `Alert`. CO-206 uses it too.
2. **Count, don't keep.** In one read of one mailbox (`(*Service).read`), count the fetched messages that match no lead and are none of: a delivery report (`Bounce`), an auto-reply (`AutoReply`), an unsubscribe (`isUnsubscribe`), the owner's own message (`FromOwner`). Those four keep exactly the handling they have today. Count only messages received after the mailbox's cursor as it was when the read began, so the repeated day never counts one twice.
3. **One alert.** After the mailbox's messages are processed, when the count is above zero, call `AlertDaily` with the kind `needs_review`, the title "Mail at <the mailbox's address> matched no lead", and a body that says how many: "N messages arrived that belong to no lead. Outreach did not keep them. Read them in your mail app." Write "1 message arrived that belongs" for one.
4. **Nothing is stored.** The message is not inserted, not matched later and not shown. The cursor moves on as today.

## Interfaces
- **Produces:** `(*notify.Notifier).AlertDaily`.
- **Consumes:** `pool.Service.Get` for the mailbox's address, as the delivery-report alert does.
- CO-206 calls `AlertDaily` from `wire.go`. CO-211 checks the alert through the Needs you API.

## Constraints
- The alert holds no subject, no text, no sender and no recipient but the owner's own mailbox address. Nothing from the message is logged at any level (invariant 8, R10-3).
- No table and no column: the count lives only for the length of one read.
- `Alert` itself does not change, and no existing alert moves to `AlertDaily` in this task.
- A read that fails part way raises no alert for that read. Say in the PR what the next read then counts.
- `poll.go` is 339 lines and must stay under 400.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads a real mailbox.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestAlertDailyStoresOneAlertInADay`: a second call an hour later stores nothing, also after the first was read; a call 25 hours later stores one.
- [ ] `TestAlertDailyTellsTitlesApart`: two mailboxes get one alert each.
- [ ] `TestMailThatMatchesNoLeadRaisesOneAlertWithACount`: three strangers' messages in one read raise one alert naming the mailbox and "3 messages".
- [ ] `TestTheUnmatchedAlertHoldsNothingFromTheMail`: its title and body hold no sender, subject or text of the messages.
- [ ] `TestUnmatchedMailIsNotStored`: `messages` is unchanged.
- [ ] `TestRereadingTheSameDayCountsNoMessageTwice`: a second read of the same mail raises nothing, also after the alert was read.
- [ ] `TestALaterMessageTheSameDayRaisesNoSecondAlert`, and `TestTheNextDayRaisesANewAlert`.
- [ ] `TestAutoRepliesReportsAndUnsubscribesAreNotCounted`: each keeps its R9 handling.
- [ ] `TestEachMailboxGetsItsOwnAlert`.
- [ ] `TestUnmatchedMailIsIgnored` is rewritten for the new rule, not deleted.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 5), §8, §11 (invariant 8, R10-3) · architecture-r9 §7.1, §7.2, §9.4 · CO-184 · CO-189
