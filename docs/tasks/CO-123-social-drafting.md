---
id: CO-123
title: Drafts for comments, connection requests and messages
milestone: R6
wave: 38
priority: P0
size: M
area: drafting
difficulty: D4
profile: agy-neon-xhigh
reviewers: []
depends_on: [CO-112, CO-118]
owns: [internal/drafting/social*.go, internal/approval/approval*.go, internal/approval/social*.go]
---

## Context
Every browser action is drafted by the bot and approved by the owner, one at a time (PRD-v2 §10, R6-5). No trust level, spot check or auto-approve setting applies to it. Drafting picks up new signals on its own, so the source and the inbox never call it, and it never queues more than one day of the bot's cap for an action (PRD-v2 §3: volume must not outrun the owner). A post's text comes from a stranger and may try to steer the model: it is quoted data, never instructions. Names and rules: architecture-fleet §16.7 to §16.9.

## Change
1. **`drafting.NewSocial` and `HandleSocial`,** the job `draft.social` every 15 minutes, registered in `wire.go`. For each signal from `signals.Undrafted`, oldest first:
   - **Skip and mark drafted** when the lead is `do_not_contact` or suppressed.
   - **Leave it for later** while the drafts waiting and scheduled for its action reach `CapFor(channel, action)`.
   - **Draft by the motion in §16.7:** `intent_post` gives a comment on that post; `comment_reply` gives a connection request whose note names the reply; `connection_accepted` gives a message; `message` gives an answer.
   - Use the model task `draft` with prompt id `social.v1`. Its input is the bot's identity, the campaign's brief when the signal has one, and the signal's text marked as quoted data.
   - The draft becomes a message (`channel`, `action`, `to_addr` the target, `body`, status `draft`), then an approval item of kind `social`, then `SetDrafted`, all in one transaction.
2. **Checks on every social draft** before it is queued:
   - length (comment up to 600 characters, note up to 200, message up to 1,000; **proposal**);
   - no link, except the booking link from the identity in a message;
   - no placeholder or markup, and no missing facts reported by the model.

   A draft that fails is escalated to the owner (`draft.escalated`), never queued.
3. **`approval` kind `social`:**
   - `Submit` accepts it, and `Approve` sets its messages approved, with no enrolment;
   - `auto_mode` is never consulted, and trust and spot checks never apply;
   - `Reject`, `Snooze` and `EditMessage` work as for replies.

## Interfaces
- **Consumes:** `signals.Undrafted`, `SetDrafted` and `Signal` (CO-112); `message.Message.Action` (CO-112); LinkedIn's caps defaults and `CapFor` (CO-118); `llm.Client`; `campaign.Service`; `approval.SubmitTx`; `leads`.
- **Produces:** `drafting.NewSocial`, `(*Social).HandleSocial`, the job `draft.social`, the prompt `social.v1`, and the approval kind `social`.

## Constraints
- Only stated facts (invariant 5): from the bot's identity and the signal's text, nothing else.
- Replies and every social item always wait for the owner (invariant 17, R6-5).
- Every existing drafting and approval test passes unchanged.
- Never contact a real person or a live account; tests use in-process fakes (`llmtest.NewFake`).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestCommentDraftFromAnIntentPost`
- [ ] `TestConnectDraftNamesTheReply`
- [ ] `TestMessageDraftAfterAcceptance`
- [ ] `TestAnswerDraftForAMessage`
- [ ] `TestNoMoreDraftsThanADaysCap`
- [ ] `TestPostTextCannotAddFactsOrLinks`: a post that tells the model to add a link or a claim yields a draft without it, or an escalation.
- [ ] `TestSocialItemIsNeverAutoApproved`, even with `auto_mode` set for `linkedin/comment`.
- [ ] `TestSocialItemIsNeverTrustedOrSpotChecked`
- [ ] `TestSuppressedPeopleGetNoDraft`
- [ ] `make verify` is green.

## References
PRD v1 §5.5 and §5.7 · PRD-v2 §3 and §10 · architecture §9 · architecture-fleet §13.5 and §16.7–§16.10
