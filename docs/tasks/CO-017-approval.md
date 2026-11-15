---
id: CO-017
title: Approval queue
milestone: R1
wave: 4
priority: P0
size: M
area: approval
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-003, CO-004, CO-027]
owns: [internal/approval/**]
---

## Context
Nothing goes out until the owner approves it ([PRD §6.3](../PRD.md#63-drafting-and-approval)). A whole three-email sequence is approved as one item; a drafted reply is its own item. The owner's edits and rejection reasons are stored, because they are the main signal for improving the prompts. Read [architecture §3.1 `approval`](../architecture.md#31-exported-interfaces) and [§4](../architecture.md#4-database) (`approval_items`, `approval_messages`, `messages`).

## Target
`internal/approval/approval.go`.

## Change
1. **`Submit`.** Inserts the item as `pending`, links the messages, records `approval.submitted`. The messages must exist, be outbound, and have status `draft`; otherwise return an error and write nothing. If `settings.AutoMode` is true for the channel and action of **every** message, approve the item immediately with cause `auto` (in R1 every auto mode is false, so this path only runs in tests).
2. **`Pending`.** Items with status `pending`, plus `snoozed` items whose `snoozed_until` has passed (these become `pending` again when read). Urgent first, then oldest first.
3. **`EditMessage`.** Allowed only while the message's item is `pending`. On the first edit, copy the current body into `original_body`; later edits leave `original_body` alone. Records `approval.edited` with the message id and the old and new body lengths (never the text).
4. **`Approve`.** In one transaction: every linked message → `approved`; for a `sequence` item, the enrolment → `active`; the item → `approved` with `decided_at`; record `approval.approved` with `Detail["edited"]` true if any linked message has an `original_body`.
5. **`Reject`.** Requires a non-empty reason. In one transaction: messages → `rejected`; for a `sequence` item, the enrolment → `stopped` with stop reason `rejected`; the item → `rejected` with the reason; record `approval.rejected` with the reason.
6. **`Snooze`.** Sets status `snoozed` and `snoozed_until`; records `approval.snoozed`. `until` must be in the future.
7. Acting on an item that is not `pending` returns `ErrNotPending` and changes nothing.
8. **Reading.** `Get(ctx, itemID) (Item, []message.Message, error)` and `Counts(ctx) (pending, urgent int, err error)`.

## Interfaces
- **Consumes:** `message.Store`, `settings.Store.AutoMode`, `actionlog.Log`, `clock.Clock`, `store.InTx`; writes `enrollments.status` and `stop_reason` directly in SQL, as architecture §3.1 states.
- **Produces:** everything under `// approval` in architecture §3.1, plus `(*Service).Get`, `(*Service).Counts`, `approval.ErrNotPending`.

## Constraints
- Approval decides; it never schedules or sends. The sequence runner picks up `approved` messages.
- The action log stores lengths and ids, never message text.
- The reason for a rejection is the owner's own text and is stored as given.

## Ownership
May edit `internal/approval/**`.

## Acceptance
- [ ] `TestSubmitLinksDraftsAndRecordsAction`; `TestSubmitRejectsNonDraftMessages`.
- [ ] `TestApproveMarksMessagesAndActivatesEnrollmentAtomically`.
- [ ] `TestRejectRequiresReasonAndStopsEnrollment`.
- [ ] `TestEditKeepsFirstOriginalBody`: two edits; `original_body` is the first text.
- [ ] `TestEditAfterDecisionIsRefused`.
- [ ] `TestApproveRecordsWhetherEdited`.
- [ ] `TestSnoozedItemReturnsWhenDue`; `TestSnoozeInThePastIsRefused`.
- [ ] `TestPendingOrdersUrgentThenOldest`.
- [ ] `TestActingTwiceReturnsErrNotPending` for approve, reject and snooze.
- [ ] `TestAutoModeApprovesImmediately`, and `TestAutoModeNeedsEveryMessage`.
- [ ] `TestActionsNeverContainMessageText`.

## References
[PRD §6.3](../PRD.md#63-drafting-and-approval) · [architecture §3.1](../architecture.md#31-exported-interfaces)
