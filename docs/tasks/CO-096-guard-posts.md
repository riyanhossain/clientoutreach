---
id: CO-096
title: The safety guard publishes posts
milestone: R5
wave: 31
priority: P0
size: L
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-090, CO-091]
owns: [internal/safety/**]
---

## Context
Every outbound message goes through `safety.Guard` (invariant 1), and nothing goes out twice (invariant 2). In R5 a post target is outbound too (invariant R5-3). It has no lead and no recipient, so the lead checks don't apply. The pause, the network's channel state, the network's daily cap, working hours and the ledger do. Since CO-090, `send_ledger` holds a row per post target. The guard's reads (`Begin`, `openRow`, `Unresolved`) assume a `message_id` and a lead, so they must learn post rows before any post row exists. Names and rules: architecture-fleet §15.3 and §15.5.

## Target
`internal/safety`: `guard.go`, `ledger.go`, `caps.go`, and a new `post.go` for the post path.

## Change
1. **`Send.PostTargetID`** and **`LedgerEntry.PostTargetID`**. A `Send` with `Action` `post` is accepted only when `Channel` is in `settings.SocialNetworks()`, `PostTargetID` is set, and `LeadID`, `MessageID` and `MailboxID` are 0. Anything else is an error, and nothing goes out.
2. **`Authorize` for a post** checks, in order:
   - the pause (`paused`);
   - the network's channel state (`channel_stopped`);
   - today's `<network>/post` count against `CapFor` (`cap_reached`, retried at the next day's window);
   - working hours (`outside_hours`).

   A post skips the do-not-contact, fleet, country, ramp, mailbox and server checks, because it reaches no person. It never calls the fleet.
3. **`Begin` for a post:**
   - one ledger row per `post_target_id`;
   - a confirmed or unresolved row gives `ErrAlreadySent`; a failed row is reused;
   - the cap and the 90-second gap are re-checked in its transaction, keyed by the network and `post`;
   - it records `send.attempted` with `post_target_id` and no lead.
4. **`Confirm` and `Fail` for a post row** record `send.succeeded` or `send.failed` with `post_target_id`, and the network's last success. No ramp starts, no fleet claim is made, and no mailbox is touched.
5. **`Unresolved` lists post rows and email rows**, oldest first. `openRow` reads a post row without a message or a lead.
6. **`EffectiveCap(ctx, network, "post")`** returns the network's cap, for the screens.

## Interfaces
- **Consumes:**
  - `send_ledger.post_target_id` (CO-090);
  - `settings.SocialNetworks` and the post-cap fallback in `settings.Store.CapFor` (CO-091);
  - the existing guard.
- **Produces:**
  - `safety.Send.PostTargetID` and `safety.LedgerEntry.PostTargetID`;
  - the `post` path through `Authorize`, `Begin`, `Confirm`, `Fail`, `Unresolved` and `EffectiveCap`.

## Constraints
- Every existing safety test passes unchanged; the email path behaves exactly as before.
- No new block reason, and no way to skip a check.
- Untested branches in `safety` are blockers.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPostTakesTheOnePath` (Authorize, Begin, Confirm write one ledger row by post target)
- [ ] `TestPostIsNeverHandedOverTwice` (confirmed and unresolved give `ErrAlreadySent`; failed is reused)
- [ ] `TestPostBlockedWhenPausedOrNetworkStopped`
- [ ] `TestPostCapIsPerNetwork` (a full Bluesky day blocks neither Mastodon nor email)
- [ ] `TestPostOutsideHoursWaits`
- [ ] `TestPostNeverAsksTheFleet` (with a fleet fake that records calls)
- [ ] `TestMalformedPostSendIsRefused`
- [ ] `TestUnresolvedListsPostsAndEmails`
- [ ] `make verify` is green.

## References
PRD-v2 §10 and §11.1 · architecture §3.1 (`safety`) and §9 (invariants 1 to 3) · architecture-fleet §9 and §15
