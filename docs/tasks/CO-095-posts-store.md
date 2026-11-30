---
id: CO-095
title: Posts: the store, the rules a post must pass, and the owner's decisions
milestone: R5
wave: 31
priority: P0
size: L
area: posts
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-090, CO-091]
owns: [internal/posts/posts*.go, internal/posts/validate*.go, internal/posts/decide*.go, internal/posts/targets*.go, internal/posts/fixture_test.go]
---

## Context
Posts are drafted in weekly batches for one approval sitting (PRD-v2 §11.1), and always wait for the owner (PRD-v2 §10; invariant R5-1). This task builds the `posts` store: the rules every post must pass, and the owner's decisions. Planning (CO-099), the hand-off (CO-100), the outcome check (CO-101) and the screens (CO-103) all build on it. Names and rules: architecture-fleet §15.

## Target
The new package `internal/posts`: the files in `owns`.

## Change
1. **`posts.New`**, the types `Post` and `Target`, and the read and write methods in architecture-fleet §15.3 except the planner, runner and checker. SQL for `posts` and `post_targets` lives here only.
2. **`Validate(body, networks, profile)`** and **`Limit(network)`**, following architecture-fleet §15.5's list:
   - each network's length limit, counted as that network counts (check Bluesky's and Mastodon's current documentation, and cite it);
   - no mention of anyone (`@handle`, `@user@server`);
   - no placeholder and no markup;
   - links only from the identity's booking link and portfolio.
   - Each problem is a plain sentence.
3. **`WeekOf`** in the working-hours zone, Monday first.
4. **`InsertDrafts`:** posts and one `waiting` target per network, with `post.drafted` per post, in one transaction.
5. **Decisions** follow architecture-fleet §15.5, each with its action row in the same transaction:
   - `Approve` and `ApproveWeek` (`post.approved`);
   - `Edit` (`post.edited`, keeps the first `original_body`, returns an approved post to `draft`);
   - `Reject` (`post.rejected`) and `Cancel` (`post.cancelled`).
6. **Target transitions** for the runner, the check and the Channels screen:
   - `Due` and `Outstanding`;
   - `MarkHandedOver`, `MarkPublished` (`post.published`), `MarkFailed` (`post.failed`) and `Requeue`;
   - `ExpireWeeks` (`post.cancelled`).
   - A transition from the wrong state is an error and changes nothing.
7. **Wiring:** append `posts.New` to `internal/app/wire.go`, and `Deps.Posts` to `internal/web/routes.go`.

## Interfaces
- **Consumes:**
  - tables `posts` and `post_targets` (CO-090);
  - `settings.SocialNetworks`, `settings.Store.WorkingHours` and `settings.Store.Profile`;
  - the `post.*` action types (CO-091);
  - `actionlog.Log.RecordTx` and `store.InTx`.
- **Produces:**
  - `posts.New`, `posts.Service` and its methods above;
  - `posts.Post`, `posts.Target`, `posts.Validate`, `posts.Limit`;
  - `web.Deps.Posts`.

## Constraints
- Nothing here approves a post on its own: no `auto_mode`, no trust (invariant R5-1).
- A post with any target handed over can't be edited, rejected or cancelled.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestValidateRefusesMentionsPlaceholdersMarkupAndForeignLinks`
- [ ] `TestValidateUsesTheShortestNetworkLimit`
- [ ] `TestInsertDraftsMakesOneWaitingTargetPerNetwork`
- [ ] `TestApproveRefusesProblemsAndMissingFacts`
- [ ] `TestApproveWeekApprovesOnlyCleanDrafts`
- [ ] `TestEditKeepsOriginalAndReturnsToDraft`
- [ ] `TestHandedOverPostCannotChange`
- [ ] `TestExpireWeeksCancelsWhatIsLeft`
- [ ] `TestEveryDecisionWritesItsAction`
- [ ] `make verify` is green.

## References
PRD-v2 §10 and §11.1 · architecture §9 (invariants 4 and 5) · architecture-fleet §15
