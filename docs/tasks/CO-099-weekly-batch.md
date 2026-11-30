---
id: CO-099
title: The weekly batch: planning and drafting posts
milestone: R5
wave: 32
priority: P0
size: M
area: posts
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-095]
owns: [internal/posts/plan*.go, internal/posts/prompt*.go]
---

## Context
Posts are drafted in weekly batches for one approval sitting (PRD-v2 §11.1). The batch is written by the model from the bot's identity alone. Drafts may state facts only from what the owner gave (invariant 5). Nothing unparsed reaches the owner as approvable (tasks README, review focus 3). Names and rules: architecture-fleet §15.4 and §15.5.

## Target
`internal/posts/plan.go` and `internal/posts/prompt.go` (with tests), and the job's wiring.

## Change
1. **`posts.NewPlanner` and `(*Planner).Plan`**, run by the job `posts.plan` every 24 hours:
   - `ExpireWeeks` first;
   - then draft the current week when it has no posts and at least two working days are left;
   - and the coming week from three days before it starts, once.
   - Nothing is planned when `publish_networks` is empty or `posts_per_week` is 0.
2. **One model call per batch:**
   - task `draft`, prompt `post_batch` version 1;
   - it is given the identity (`settings.Store.Profile`), the bot's name and goal, the networks and their `Limit`, and the number of posts;
   - the reply is JSON: each post's body and any facts it needed and didn't have.
   - The prompt says plainly: no mentions, no invented facts, no links but the identity's.
3. **Checking the reply.** Each body goes through `Validate`. A post with a problem is still stored, with its problems shown, and can't be approved until edited.
   - A malformed, empty or refused reply inserts nothing. The job retries, then raises one `needs_review` alert.
   - A spent budget waits, as drafting does today.
4. **Times:** spread the week's posts over its working days, each at the middle of the working day in the owner's zone (proposal). Insert with `InsertDrafts`.
5. Register the handler and the schedule in `internal/app/wire.go`.

## Interfaces
- **Consumes:**
  - `posts.Service` (`WeekOf`, `Week`, `InsertDrafts`, `ExpireWeeks`), `posts.Validate` and `posts.Limit` (CO-095);
  - `settings.Store.PublishNetworks`, `PostsPerWeek` and `Profile`, and `BotName`/`BotGoal`;
  - `llm.Client`, `notify.Notifier` and `jobs.Queue` (existing).
- **Produces:** `posts.NewPlanner`, `posts.Planner.Plan`, the job `posts.plan`, and the prompt `post_batch` v1.

## Constraints
- Facts only from the identity; no lead data ever enters the prompt.
- One model call per batch; no call when nothing is to be planned.
- Never contact a real person or a live account; tests use `llmtest.NewFake` and `clock.Fake`.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPlanDraftsTheComingWeekOnce`
- [ ] `TestPlanDraftsThisWeekWhenTwoWorkingDaysAreLeft`
- [ ] `TestPlanSpreadsPostsOverWorkingDays`
- [ ] `TestPromptCarriesOnlyTheIdentity`
- [ ] `TestPostWithAProblemIsStoredButNotApprovable`
- [ ] `TestMalformedReplyInsertsNothingAndAlertsOnce`
- [ ] `TestNothingPlannedWithoutNetworks`
- [ ] `make verify` is green.

## References
PRD-v2 §7, §11.1 and §14 · architecture §9 (invariant 5) · tasks README review focus 3 · architecture-fleet §15
