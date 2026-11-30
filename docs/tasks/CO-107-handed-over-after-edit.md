---
id: CO-107
title: A hand-off is recorded even when the owner edited the post mid-flight (micro-task)
milestone: R5
wave: 33
priority: P1
size: S
area: posts
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-100]
owns: [internal/posts/targets*.go]
---

## Context
CO-100 (#348) found this. The runner calls `Authorize`, `Begin`, `Publish`, then `Confirm` and `posts.MarkHandedOver`. If the owner edits the post during that one `Publish` call, the edit returns the post to `draft`. `MarkHandedOver` then refuses ("only an approved post can be handed over"), even though the post went out with its earlier text and its ledger row is confirmed.

The ledger's unique `post_target_id` means nothing is sent twice. But the target stays `waiting` with a confirmed ledger row, and every tick returns that error.

It runs on Claude because it sits on the send path. Names: architecture-fleet §15.3 and §15.5.

## Target
`internal/posts/targets.go` and its tests.

## Change
**`MarkHandedOver`** records what happened. A `waiting` target becomes `handed_over` with the external id whatever the post's status is now, because the network already has the post.
- The post's own status and body stay as the owner left them.
- The edited text is never sent: the target is no longer `waiting`.
- Every other check stays: only a `waiting` target can be marked.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §15.3; nothing new.

## Constraints
- A target is still handed over at most once, and nothing is ever sent twice (invariant 2).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestHandOffRecordedAfterMidFlightEdit` (the post is edited to draft between `Begin` and `MarkHandedOver`; the target ends `handed_over` with its external id, and the next tick sends nothing)
- [ ] `TestOnlyAWaitingTargetIsMarkedHandedOver`
- [ ] `make verify` is green.

## References
architecture-fleet §15.3 and §15.5 · CO-095, CO-100
