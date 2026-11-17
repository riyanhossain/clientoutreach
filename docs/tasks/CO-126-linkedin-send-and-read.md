---
id: CO-126
title: A bot sends and reads on LinkedIn
milestone: R6
wave: 39
priority: P0
size: L
area: browser
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-118, CO-119, CO-122, CO-123]
owns: [internal/sequence/**, internal/inbox/**, internal/app/fleet.go]
---

## Context
An approved comment, connection request or message goes out the one way every message does: `Authorize`, `Begin`, `Send`, then `Confirm` or `Fail` (invariant 1), through the browser channel. What the person sends back comes in through the same channel: new signals, messages to classify, and stop requests that must reach every bot. A message the owner sent by hand from the same account marks the lead as handled by the owner (PRD v1 §5.6). Names and rules: architecture-fleet §16.5, §16.7 and §16.9.

## Change
1. **`sequence`:** `Option` and `WithSender(s)`, with `New` gaining `opts ...Option`.
   - The runner sends each message through the sender named by `messages.channel`; email's stays the default.
   - Its action comes from `messages.action` when that is set.
   - A browser send skips the mailbox steps. Its `Outbound` carries the action, the lead's handle, the target in `To`, and the body.
2. **Outcomes of a browser send:**
   - `no_signal` cancels the message;
   - `fleet_account_stopped` and `fleet_account_not_live` leave it scheduled for a later tick, and `fleet_account_cap` waits for its retry time;
   - `browser.ErrBusy` fails the ledger row (which `Begin` reuses) and reschedules the message at the refusal's `RetryAt`;
   - a `challenge` or `page_changed` refusal raises one `channel_stopped` alert;
   - an unknown outcome stays open and is shown to the owner, never retried (invariant 2);
   - a confirmed browser send moves the lead to `contacted`.
3. **`inbox`:** `Option` and `WithFetcher(f)`, with `New` gaining `opts ...Option`, and `HandleBrowserPoll` for the job `inbox.browser`, every 30 minutes in a fleet. For each fetcher, from its cursor in `browser_cursors`:
   - match each item to its lead by handle;
   - a comment reply or an accepted request is recorded as a signal;
   - a message is stored, inbound on that channel, and classified as an email reply is. `stop` suppresses the person's handle (shared with every bot) and moves the lead to `do_not_contact`. The answerable classes (interested, question, not now, other) record a `message` signal, and `reply.received` is recorded for the fleet's claim;
   - a message from the account whose external id the bot didn't send marks the lead as handled by the owner;
   - the cursor moves only after the items before it are recorded.
4. **Wiring** in `wire.go`: pass CO-122's browser channel to the runner and the inbox, register `inbox.browser` and its schedule, and append the `browser_cursors` setting to `internal/settings/defaults.go`.

## Interfaces
- **Consumes:** `channel/browser.Channel` and `ErrBusy` (CO-119); the guard's browser reasons and handle claims (CO-118); approved items of kind `social` (CO-123); the browser channel built in `wire.go` (CO-122); `signals.Record` and `message.Message.Action` (CO-112); `safety.Guard.Suppress`; the existing runner, inbox and classifier.
- **Produces:** `sequence.Option`, `sequence.WithSender`; `inbox.Option`, `inbox.WithFetcher`, `(*inbox.Service).HandleBrowserPoll`; the job `inbox.browser`; the setting `browser_cursors`.

## Constraints
- Email's sending and reading are unchanged; every existing sequence and inbox test passes unchanged.
- The bot reads only its own people (R6-3, invariant 8), which the fleet already filters. Don't widen it.
- Untested branches in `sequence` are blockers.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestApprovedCommentGoesThroughTheGuard`: `Authorize`, `Begin`, `Send` and `Confirm`, with a fake fleet.
- [ ] `TestBusyEnvironmentReschedules`
- [ ] `TestUnknownOutcomeIsShownNotRetried`
- [ ] `TestNoSignalCancels`
- [ ] `TestStoppedAccountWaits`
- [ ] `TestInboxRecordsSignals`
- [ ] `TestStopOnLinkedInSuppressesTheHandleForEveryBot`
- [ ] `TestOwnersOwnMessageMarksTheLeadHandled`
- [ ] `TestEmailSendsAndReadsUnchanged`
- [ ] `make verify` is green.

## References
PRD v1 §5.5 and §5.6 · PRD-v2 §6.3 and §10 · architecture §5 and §9 · architecture-fleet §9 and §16.5–§16.10
