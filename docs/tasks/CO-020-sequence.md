---
id: CO-020
title: Sequence runner and sender
milestone: R1
wave: 6
priority: P0
size: L
area: sequence
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-005, CO-012, CO-016, CO-017, CO-019, CO-027]
owns: [internal/sequence/**]
---

## Context
Once a sequence is approved, this package decides when each step goes out and sends it: paced through the working day, never in a burst, never twice, and never after the lead has replied ([PRD §5.3](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation), [§6.5](../PRD.md#65-safety-rules-enforced-in-code)). It is the only caller of a `channel.Sender`. Read [architecture §9](../architecture.md#9-invariants) (invariants 1 and 2), [§5](../architecture.md#5-jobs-and-schedules), and review focus 1 and 5 in the [tasks README](./README.md#review-focus).

## Target
`internal/sequence/runner.go`, `internal/sequence/send.go`, `internal/sequence/jobs.go`.

## Change
1. **`New`** takes, in this order, `*sql.DB`, the settings store, the message store, campaign service, leads service, guard, a `channel.Sender`, the job queue, notifier, action log, clock, and a `Refresher` (PM decision, 2026-11-16):

   ```go
   type Refresher interface{ Refresh(ctx context.Context) error } // reads the mailbox now; implemented by inbox
   ```

2. **Job `sequence.tick`** (every 5 minutes), in this order:
   1. **Schedule.** For each `active` enrolment, take its lowest-numbered message that is `approved`. Step 1 is scheduled at `guard.NextSlot`. A later step is scheduled only once the previous step is `sent`: the previous step's `sent_at` plus the difference in `offset_days`, moved forward into working hours if it falls outside them. Set `scheduled_at` and status `scheduled`.
   2. **Dispatch.** Among `scheduled` messages that are due, enqueue `message.send` for **at most one per channel per tick**, the one with the oldest `scheduled_at`, with dedupe key `send:<message_id>`. Give every other overdue message a new `scheduled_at` from `guard.NextSlot`. This is what prevents a burst after the computer was asleep.
   3. **Unresolved sends.** For each entry from `guard.Unresolved`, raise a `needs_review` alert naming the lead ("A send may or may not have gone out"). Never retry it.
3. **Job `message.send`** `{message_id}`. The handler returns nil in every case below except a failed `Refresh`; the queue must never blindly retry a send.
   1. Load the message; unless it is `scheduled` and its enrolment is `active`, return nil.
   2. **Re-read the conversation:** call `Refresher.Refresh`. If it fails, return the error (nothing was sent; the queue retries).
   3. Reload the enrolment. If it is no longer `active` (the refresh found a reply or an owner message), return nil.
   4. `guard.Authorize`. Not allowed with a `RetryAt` → set `scheduled_at` to `RetryAt` and return nil. Not allowed without one → `campaign.Stop` with reason `suppressed` or `country_mode` as the guard's reason indicates (`paused` and `channel_stopped` leave the message `scheduled` for a later tick).
   5. `guard.Begin`. `ErrAlreadySent` → return nil without sending. `ErrNotNow` (another send took the cap or the 90-second gap first) → reschedule this `message.send` at `guard.NextSlot` and return nil without sending.
   6. Set the message to `sending`, then `Sender.Send`.
   7. **Success:** `guard.Confirm`; message → `sent` with `sent_at` and `external_id`; if this is step 1, lead stage → `contacted` (cause `first_contact`); if it is the last step, enrolment → `completed`.
   8. **`channel.ErrNotSent`:** `guard.Fail`. If it also wraps `email.ErrAuth`, `guard.StopChannel("email", …)`. If this message has now failed 3 times, message → `failed` and `campaign.Stop` with reason `send_failed`; otherwise message → `scheduled` one hour from now.
   9. **Any other error (unknown outcome):** leave the ledger row open and the message `sending`. Do nothing else; the next tick raises the alert.
4. The action for the send is `first_contact` for step 1 and `follow_up` for later steps.
5. Register both handlers and the schedule in `wire.go`.

## Interfaces
- **Consumes:** `message.Store`, `campaign.Service` (`Enrollment`, `Get`, `Stop`), `leads.Service.SetStage`, `safety.Guard` (`Authorize`, `Begin`, `Confirm`, `Fail`, `Unresolved`, `NextSlot`, `StopChannel`), `channel.Sender`, `channel.ErrNotSent`, `email.ErrAuth`, `jobs.Queue`, `notify.Notifier`.
- **Produces:** `sequence.New`, `sequence.Refresher`, the `sequence.tick` and `message.send` handlers.

## Constraints
- No code path calls `Sender.Send` without a successful `Authorize` and `Begin` immediately before it.
- A message in `sending` is never sent again by this package.
- Every branch here is tested; an untested branch is a blocker.
- Tests use `emailtest` servers and `clock.Fake`. No real mail.

## Ownership
May edit `internal/sequence/**` and the shared registry files.

## Acceptance
- [ ] Approved replies (decided 2026-11-16): the tick schedules approved outbound messages with no enrolment at `guard.NextSlot(email, reply)`, and `message.send` sends them with action `reply` and `InReplyTo`/`References` through the same guard path, skipping only the enrolment checks. Tests: `TestApprovedReplyIsScheduledAndSentAsReply`, `TestReplyToSuppressedLeadIsBlocked`.
- [ ] Status writes are conditional SQL (`WHERE status = …`), and the enrolment is completed in the same transaction as the last step's `sent`. Test: `TestTickDoesNotRescheduleAStoppedMessage`.
- [ ] `TestApprovedSequenceSendsOnDaysZeroFourAndTen`: drive the clock; three messages arrive at the fake SMTP server on the right days inside working hours; the enrolment ends `completed`; the lead is `contacted`.
- [ ] `TestStepTwoWaitsForStepOneToBeSent`.
- [ ] `TestNoBurstAfterLongSleep` (review focus 1): ten sequences approved, clock advanced three days, one tick → exactly one send enqueued; the rest are re-slotted.
- [ ] `TestRefreshFindingAReplyPreventsTheSend` (review focus 5): the `Refresher` stops the enrolment → nothing is sent.
- [ ] `TestRefreshFailureSendsNothingAndRetries`.
- [ ] `TestBlockedWithRetryAtIsRescheduled` (cap reached, outside hours).
- [ ] `TestBeginNotNowIsRescheduledWithoutSending`.
- [ ] `TestSuppressedLeadStopsEnrollment`.
- [ ] `TestPausedLeavesMessageScheduled`.
- [ ] `TestAlreadySentIsNeverSentAgain`: `message.send` run twice for one message → one message at the server.
- [ ] `TestNotSentErrorIsRetriedThreeTimesThenStops`.
- [ ] `TestAuthFailureStopsTheChannel`.
- [ ] `TestUnknownOutcomeLeavesMessageSendingAndAlerts` (review focus 1): `emailtest.DropAfterData` → the message stays `sending`, a second `message.send` sends nothing, and the next tick raises one `needs_review` alert.
- [ ] `TestCancelledEnrollmentSendsNothing`.

## References
[PRD §5.3, §6.5](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation) · [architecture §9](../architecture.md#9-invariants)
