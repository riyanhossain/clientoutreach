---
id: CO-186
title: Sending failures are told apart, and a mailbox pauses sooner
milestone: R9
wave: 55
priority: P1
size: L
area: sending
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-181]
owns: [internal/sequence/send*.go, internal/sequence/mailbox*.go, internal/sequence/runner*.go, internal/sequence/refused*.go, internal/sequence/pause*.go, internal/sequence/fixture_test.go, internal/channel/channel.go, internal/channel/email/send*.go, internal/channel/email/emailtest/smtp*.go, internal/pool/health*.go, internal/pool/pause*.go, internal/pool/fixture_test.go, internal/inbox/health_test.go, internal/inbox/mailboxes_test.go, internal/channel/email/emailtest/emailtest.go, internal/api/connections_mailboxes.go]
---

## Context
Every failure before the message data counts against the message (`sequence/send.go`, `notSent`), and three end the enrolment as `send_failed` with no alert. So a DNS fault, a dropped connection or a provider's daily limit ends good enrolments, while a recipient the server refuses outright is retried twice more. The pool's pause thresholds also need 5 bounces or 5 stop requests (`pool/health.go`), which a mailbox sending a handful a day does not reach for weeks.

## Target
Each kind of failure gets the treatment it deserves (the table in architecture-r9 §8.3), and the pool pauses at low volume.

## Change
1. **`channel.ErrRecipientRefused`.** The email channel wraps it, with `channel.ErrNotSent`, when the server answers RCPT with a 5xx. A 4xx is not it.
2. **`notSent` by kind:**
   - **The recipient is refused for good:** a bounce. Suppress the address, stop the enrolment as `bounced`, and record a `bounce` event with the pool, so health counts it. No retry.
   - **The recipient is refused for now (4xx):** as today. Retry in an hour; the third ends the enrolment as `send_failed`, now with a `needs_review` alert.
   - **The login is rejected:** the mailbox pauses (`login_rejected`), as today. The message is not counted.
   - **The server refuses the sender** (MAIL FROM, or a 5xx before RCPT, such as a daily limit): the mailbox pauses with the new reason `sender_refused` and an alert. The message waits, uncounted.
   - **DNS, connection or TLS fails:** the message waits an hour, uncounted. Three such failures in a row on one mailbox, with no confirmed send between, pause it with the new reason `server_unreachable` and an alert. Count them from the action log, as `failures` does today.
3. **Thresholds** in `pool/health.go`: at least **3** bounces over 5% of confirmed sends, or at least **3** stop requests over 3% of people contacted. They were 5 and 5. They stay constants.
4. **One `send.blocked` per pause.** A message held by a paused mailbox writes the action once, not on every tick.
5. **The greeting.** The SMTP client says EHLO with the mailbox's domain, not `localhost`.

## Interfaces
- **Produces:** `channel.ErrRecipientRefused`; the pause reasons `sender_refused` and `server_unreachable`, which `pool.Pause` takes as it takes any reason.
- **Consumes:** `safety.Guard.Fail`, `safety.Guard.Suppress`, `pool.Service.Record`, `pool.Service.Pause`, `notify.Notifier.Alert`.
- The tick (`internal/sequence/jobs*.go`) belongs to CO-190, including the repair of a message left `sending`. The guard belongs to CO-188.

## Constraints
- Every send still goes `Authorize` → `Begin` → `Send` → `Confirm` or `Fail` (invariant 1). A send whose outcome is unknown is never retried (invariant 2).
- A paused mailbox sends nothing until the owner resumes it (invariant 16). Nothing here resumes one.
- The thresholds are not settings (invariant 15).
- Untested branches in `sequence` and `channel/email` are blockers.
- The two `fixture_test.go` files are yours; later tasks add their helpers in their own test files.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestRecipientRefusedForGoodIsABounce`: the address is suppressed, the enrolment is `bounced`, the pool has a bounce event, and nothing is retried.
- [ ] `TestRecipientRefusedForNowRetriesAndTheThirdEndsWithAnAlert`.
- [ ] `TestRejectedLoginPausesTheMailboxAndDoesNotCountTheMessage`.
- [ ] `TestSenderRefusedPausesTheMailboxWithAnAlert`: the message is still scheduled.
- [ ] `TestThreeConnectionFailuresInARowPauseTheMailbox`, and `TestAConfirmedSendResetsTheCount`.
- [ ] `TestRCPT5xxIsErrRecipientRefusedAndRCPT4xxIsNot`, against the fake SMTP server.
- [ ] `TestTwoBouncesNeverPause` and `TestThreeBouncesOfFiftyNinePause`; the same pair for stop requests.
- [ ] `TestAPausedMailboxWritesOneSendBlocked`.
- [ ] `TestGreetingNamesTheMailboxDomain`.
- [ ] `make verify` is green.

## References
architecture-r9 §8.3 · audit P1-6, P1-7 · architecture §9 (invariants 1, 2) · architecture-fleet §13.3 (health), §13.5 (invariant 16)
