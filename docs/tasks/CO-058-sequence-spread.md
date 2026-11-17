---
id: CO-058
title: Sequences spread across the pool
milestone: R3
wave: 20
priority: P0
size: M
area: sequence
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-055, CO-056]
owns: [internal/sequence/**, internal/inbox/refreshmailbox.go]
---

## Context
The bot spreads new sequences across its healthy mailboxes, and a conversation stays on the mailbox that started it (PRD-v2 §9.1). Today dispatch sends at most one message per channel per 5-minute tick, which caps a bot near 96 a day. Names and rules: architecture-fleet §13.

## Change
1. **Choosing a mailbox:** when a sequence's first step is first scheduled, it takes the sendable mailbox with the most first-contact room today, and every message of the enrolment carries that `mailbox_id`. Only an unsent first step may move, when its mailbox is paused or removed.
2. **Per mailbox:** dispatch, the refresh before a send (`Refresher.RefreshMailbox`), and the next slot.
3. **A rejected login** pauses only that mailbox (`login_rejected`), not the whole channel.
4. **`(*Runner).SendPreflightTest(ctx, mailboxID, to)`** sends one plain preflight message through the guard with action `preflight_test`: `Authorize`, `Begin`, the mailbox's `Send`, then `Confirm` or `Fail` (invariant 1). Wire `email.Config.Pool` and `safety.WithPool` in `internal/app/wire.go` (CO-055 leaves both unwired, so `main` behaves as version 1 until this lands).
5. **`refused()`:** `mailbox_paused` waits; `server_cap` and `fleet_server_cap` wait for the retry time; `mailbox_removed` ends the enrolment.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- A pool of one paces exactly as version 1.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestNewSequencesSpread`
- [ ] `TestConversationStaysOnMailbox`
- [ ] `TestUnsentFirstContactMovesOffPaused`
- [ ] `TestFollowUpWaitsForPausedMailbox`
- [ ] `TestOneSendPerMailboxPerTick`
- [ ] `TestRejectedLoginPausesOnlyThatMailbox`
- [ ] `TestPreflightTestGoesThroughTheGuard`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
