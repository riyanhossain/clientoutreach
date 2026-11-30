---
id: CO-091
title: Publishing names: settings, config, action types and summary fields
milestone: R5
wave: 30
priority: P0
size: M
area: settings
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-089]
owns: [internal/settings/publish.go, internal/settings/publish_test.go, internal/settings/settings.go, internal/config/**, internal/actionlog/types.go, internal/actionlog/types_test.go, internal/fleetclient/types.go, internal/fleetclient/types_test.go]
---

## Context
An additive interface task (pm-playbook §8). Several R5 tasks share settings keys, a config value, action types and two summary counts. They land here first, so no later task has to invent them or wait on another task in its wave. Names and rules: architecture-fleet §15.3 and §15.4.

## Target
`internal/settings/publish.go` (new), the `CapFor` fallback in `internal/settings/settings.go`, `internal/config`, `internal/actionlog/types.go`, `internal/fleetclient/types.go`.

## Change
1. **`settings.SocialNetworks()`** returns `bluesky`, `mastodon` and `linkedin`, in that order.
2. **`publish_networks`** (`[]string`, default empty):
   - `PublishNetworks` reads it.
   - `SetPublishNetworks` refuses an unknown network and a duplicate, and pairs the change with its `settings.changed` row, as other setters do (CO-028).
3. **`posts_per_week`** (int, default 3): `PostsPerWeek` reads it; `SetPostsPerWeek` accepts 0 to 14 and refuses anything else.
4. Append the `lookupKey` cases for both keys to `internal/settings/defaults.go` (a shared registry file).
5. **`CapFor` fallback.** When `caps` (stored or default) has no pair for channel `bluesky`, `mastodon` or `linkedin` with action `post`, `CapFor` returns that network's default post cap: 2, 2 and 1. A stored pair wins. Nothing else about `CapFor` changes: email pairs read exactly as before, and the `caps` default list is not edited.
6. **`config.Config.PostizAPI`**, read from `OUTREACH_POSTIZ_API` by `config.Load`; empty when unset.
7. **Action types** `post.drafted`, `post.approved`, `post.edited`, `post.rejected`, `post.cancelled`, `post.published`, `post.failed` in `actionlog`.
8. **`fleetclient.Summary`** gains `Today.Posts` and `NeedsYou.Posts` (int). The fleet and the instance ignore them until CO-105 fills them; old summaries without them decode as zero.

## Interfaces
- **Consumes:** `settings.Store.Get`/`Set`, `WithTx`, `CapFor`; `config.Load`; `actionlog` types; `fleetclient.Summary` (all existing).
- **Produces:** `settings.SocialNetworks`, `PublishNetworks`, `SetPublishNetworks`, `PostsPerWeek`, `SetPostsPerWeek`, the post-cap fallback in `CapFor`; `config.Config.PostizAPI`; the seven `post.*` action types; `Summary.Today.Posts`, `Summary.NeedsYou.Posts`.

## Constraints
- Additive only. Every existing settings, config, actionlog, fleetclient and safety test passes unchanged.
- No R5 screen writes a post cap. A stored post pair exists only if a later release adds a screen for it.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSocialNetworksAreBlueskyMastodonLinkedIn`
- [ ] `TestSetPublishNetworksRefusesUnknownOrDuplicate`
- [ ] `TestPostsPerWeekDefaultsToThreeAndStaysInRange`
- [ ] `TestPostCapFallsBackToNetworkDefault` (a stored post pair wins; email pairs unchanged)
- [ ] `TestConfigReadsPostizAPI`
- [ ] `TestSummaryPostCountsRoundTrip` (and an old summary decodes with zeros)
- [ ] `make verify` is green.

## References
PRD-v2 §11.1 and §13.1 · architecture §3.1 and §7 · architecture-fleet §7 and §15.3–15.4
