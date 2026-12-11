---
id: CO-184
title: A header unsubscribe, or a stop in an auto-reply, is a stop
milestone: R9
wave: 55
priority: P0
size: M
area: inbox
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-181]
owns: [internal/inbox/**]
---

## Context
Every email carries `List-Unsubscribe: <mailto:…?subject=unsubscribe>` (`internal/channel/email/send.go`). A mail program that uses it sends a new message with that subject and an empty body. But stop detection reads only the body (`inbox/classify.go`, `isStopRequest`), and the auto-reply branch runs first (`inbox/poll.go`, `process`). So a header unsubscribe is left to the model, and one marked as automatic only delays the sequence a week. Separately, a message that matches no lead is dropped without a word, delivery reports included.

## Target
Every stop is a stop, in code, before the model and before the auto-reply branch (architecture-r9 §7.1).

## Change
1. **What a stop is.** A message is a stop when its subject, trimmed and in lower case, is exactly `unsubscribe`, or when its own text (`ownText`) holds a stop phrase, as `isStopRequest` decides today.
2. **Where it is checked.** In `process`, for every matched message that is neither a delivery report nor the owner's own, before the auto-reply branch. A stop takes the path a reply classified `stop` takes today: the lead, its addresses and, for a business, its domain go on the do-not-contact list, its planned steps are cancelled, and the pool counts a stop against the mailbox. No model call is made.
3. **An auto-reply with a stop phrase is a stop.** A plain out-of-office is treated as today.
4. **A header unsubscribe quotes no message.** `match` already falls back to the sender's address and then its domain; keep that.
5. **An unsubscribe that matches no lead** (subject exactly `unsubscribe`) still puts its sender's address on the do-not-contact list through `safety.Guard.Suppress`, with no lead, and raises one `needs_review` alert.
6. **A delivery report that matches no message** raises one `needs_review` alert instead of being dropped. The alert names the mailbox it arrived at, never an address.

## Interfaces
- **Consumes:** `channel.Inbound` as it is today, `safety.Guard.Suppress`, `notify.Notifier.Alert`, `pool.Service.Record`.
- **Produces:** nothing new. CO-189 changes how messages are fetched and parsed and does not touch this package.

## Constraints
- A stop never depends on the model (R9-2).
- Do-not-contact is permanent (invariant 3). Nothing here removes an entry.
- Alert titles and log lines hold no email address at Info level.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestHeaderUnsubscribeWithAnEmptyBodyIsAStop`: the lead is suppressed, its planned steps are cancelled, and the fake model saw no call.
- [ ] `TestHeaderUnsubscribeMarkedAutomaticIsStillAStop`.
- [ ] `TestAutoReplyWithAStopPhraseIsAStop`, with "please remove me".
- [ ] `TestPlainOutOfOfficeOnlyDelaysTheSequence`.
- [ ] `TestUnmatchedUnsubscribeSuppressesItsSenderAndAlertsOnce`.
- [ ] `TestUnmatchedDeliveryReportAlertsOnce`.
- [ ] `TestSubjectThatOnlyContainsUnsubscribeIsLeftToTheBody`: "Re: how do I unsubscribe my old list?" is not a stop by its subject.
- [ ] `make verify` is green.

## References
architecture-r9 §7.1, §7.2, §12 (R9-2) · audit P0-3 · architecture §9 (invariant 3)
