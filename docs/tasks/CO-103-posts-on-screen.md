---
id: CO-103
title: Posts on screen: the week's batch, published posts and networks on Channels
milestone: R5
wave: 32
priority: P0
size: L
area: web
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-093, CO-095, CO-096, CO-098]
owns: [internal/web/posts*.go, internal/web/templates/posts/**, internal/web/channels.go, internal/web/channels_test.go, internal/web/templates/channels/**, internal/web/approvals.go, internal/web/templates/approvals/**]
---

## Context
The owner approves a week of posts in one sitting (PRD-v2 §11.1), sees what went out and where, and resumes a network that stopped. Since CO-096, `Guard.Unresolved` returns post hand-offs with an unknown outcome beside emails. The Channels screen must show them and let the owner resolve them, because it reads a message for every entry today. Names and rules: architecture-fleet §15.

## Target
A new Posts screen, the networks and unresolved posts on Channels, and a card on Approvals, as in `design/out/posts.html`, `channels.html` and `approvals.html`.

## Change
1. **Posts:**
   - `GET /posts`, as designed;
   - `POST /posts/week/{week}/approve` (`ApproveWeek`);
   - `POST /posts/{id}/edit`, `POST /posts/{id}/reject` and `POST /posts/{id}/cancel`.
   - Append the routes to `internal/web/routes.go` and a "Posts" entry to `internal/web/nav.go`.
2. **Approvals:** a card with the count of drafts waiting (`posts.Service.Pending`), linking to Posts.
3. **Channels:**
   - a row per network in `publish_networks`: `Guard.ChannelState`, the publisher's `Health`, today's posts against `Guard.EffectiveCap(network, "post")`, the stop reason in plain words, and Resume (the existing route);
   - unresolved post hand-offs listed with the emails, by `LedgerEntry.PostTargetID`;
   - "It went out" is `Guard.Confirm` plus `MarkHandedOver`; "It did not" is `Guard.Fail` plus `Requeue`;
   - an unresolved email behaves exactly as before.
4. Text from Postiz or the model is escaped. A link is shown only when it is http or https.

## Interfaces
- **Consumes:**
  - `posts.Service` (`Week`, `Pending`, `Get`, `ApproveWeek`, `Edit`, `Reject`, `Cancel`, `MarkHandedOver`, `Requeue`) and `web.Deps.Posts` (CO-095);
  - `safety.LedgerEntry.PostTargetID`, `Guard.EffectiveCap` for posts and `Guard.Confirm`/`Fail` for post rows (CO-096);
  - `web.Deps.Publishers` (CO-098);
  - `settings.Store.PublishNetworks` (CO-091);
  - the designs (CO-093).
- **Produces:** the routes above and the "Posts" navigation entry.

## Constraints
- No `template.HTML` on text from a model or from Postiz.
- Every `POST` passes the origin check.
- Plain words; no container names or variable names on screen.
- Never contact a real person or a live account; tests use the fake Postiz.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPostsScreenShowsTheWeekAndItsProblems`
- [ ] `TestApproveWeekButtonApprovesOnlyCleanPosts`
- [ ] `TestEditOnScreenReturnsApprovedPostToDraft`
- [ ] `TestUnresolvedPostIsResolvedByTheOwner` (both answers)
- [ ] `TestUnresolvedEmailUnchanged`
- [ ] `TestChannelsShowsEachNetworkAndItsStopReason`
- [ ] `TestPublishedLinkIsEscapedAndHTTPOnly`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §10, §11.1 and §13.3 · architecture §8 and §9 (invariant 2) · architecture-fleet §15
