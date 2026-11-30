---
id: CO-105
title: Posts on the fleet screen: summary counts and Needs you
milestone: R5
wave: 33
priority: P1
size: S
area: fleet
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-091, CO-095]
owns: [internal/summary/**, internal/fleet/web/needs*.go, internal/fleet/web/rows.go, internal/fleet/web/fleetrow_test.go, internal/fleet/web/templates/fleet.html, internal/fleet/web/templates/needs.html, internal/fleet/web/templates/bot.html, internal/fleet/web/fleet.go, internal/fleet/web/bot.go, internal/e2e/fleet_screens_test.go, internal/e2e/fleet_test.go]
---

## Context
The fleet screen answers what each bot got done and what needs the owner (PRD-v2 §13.1). "Today's work" includes posts, and drafts waiting for approval belong in "Needs you". CO-091 added `Summary.Today.Posts` and `Summary.NeedsYou.Posts`; this task fills and shows them. Names and rules: architecture-fleet §7 and §15.

## Target
`internal/summary` and the fleet's main, bot and Needs-you screens, as in `design/out/fleet.html`.

## Change
1. **`Summary.Today.Posts`:** the post targets whose ledger row was confirmed during the bot's local day.
2. **`Summary.NeedsYou.Posts`:** posts in `draft` of the current or a coming week.
3. **The fleet screens:** posts in each bot row's and the bot screen's "Today's work"; "N posts to approve" in Needs you, linking to that bot's `/posts` through its own port. A stopped bot shows dashes, never zeros or old figures as current.

## Interfaces
- **Consumes:**
  - `Summary.Today.Posts` and `Summary.NeedsYou.Posts` (CO-091);
  - the `posts` table and `send_ledger.post_target_id` (CO-090, through CO-095's package being in place);
  - `summary.Service.Now` and the fleet's rows and Needs-you list (existing).
- **Produces:** the two counts filled in, and their place on the fleet screens.

## Constraints
- A summary carries counts only, never a post's text or a link.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSummaryCountsPostsHandedOverToday`
- [ ] `TestSummaryCountsDraftsWaiting`
- [ ] `TestNeedsYouListsPostsToApprove`
- [ ] `TestStoppedBotShowsDashesForPosts`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §13 · architecture-fleet §7 and §15
