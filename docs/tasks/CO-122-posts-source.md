---
id: CO-122
title: Finding people by their posts
milestone: R6
wave: 38
priority: P0
size: M
area: leads
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-112, CO-119]
owns: [internal/sources/posts/**, internal/campaign/jobs*.go, internal/campaign/campaign*.go, internal/app/fleet.go, internal/app/fleet_test.go]
---

## Context
On LinkedIn, the bot finds people by the posts in which they ask for what the bot offers, and that post is the signal that allows a comment (PRD v1 §5.5, PRD-v2 §11.2, R6-6). **Platform terms (an owner decision):** searching LinkedIn through the owner's account is automated access that its terms forbid (architecture-fleet §16.11). The fleet limits reads per account. This task only records people and signals; drafting picks the signals up on its own (CO-123). R4 may have reshaped campaigns and sources: build on what is on `main`, and `ask` if the campaign model no longer fits. Names and rules: architecture-fleet §16.7 to §16.9.

## Change
1. **Package `sources/posts`** (§16.8), with `HandleSearch` for `source.posts.search {campaign_id, phrase}`:
   - the campaign's channel names the searcher;
   - for each post, `leads.Upsert` a `person` lead with the author's name, `Source` `posts`, `SourceRef` `<network>:<handle>`, and a published `handle` identity on that channel;
   - then `signals.Record` an `intent_post` with the campaign, the post's address, its text, its external id and its time.
2. **Waiting, not failing:**
   - a busy environment (`browser.ErrBusy`) or a lease refusal retries the job at `RetryAt`;
   - `read_limit` waits for the next day;
   - `ErrNoEnvironment`, or an account that isn't readable, ends the job quietly, since the Channels screen shows why.
3. **`campaign`:**
   - source `posts` is valid only with a browser channel, and `source_config_json` `{"phrases": [...]}` with 1 to 10 phrases of up to 100 characters each;
   - `HandleSource` enqueues one `source.posts.search` per phrase a day (dedupe key: campaign, phrase and day);
   - `HandleEnroll` skips campaigns whose channel isn't email.
4. **`internal/app/fleet.go`:** one `fleetclient.Client` for the guard and for the browser channels. In a fleet, `wire.go` builds `browser.New("linkedin", client)`, builds the source, and registers `source.posts.search`. A standalone bot builds neither.

## Interfaces
- **Consumes:** `channel/browser.Channel.Search` and `ErrBusy`, `fleetclient.Refusal`, `fleetclient.ErrNoEnvironment` (CO-119); `signals.Record` (CO-112); `leads.Upsert`; `campaign.Service`; `jobs`; the existing `fleetOptions`.
- **Produces:** package `sources/posts` (`Searcher`, `New`, `Source.HandleSearch`); the job kind `source.posts.search`; the campaign source `posts`; the browser channel built in `wire.go` for CO-126 to pass on.

## Constraints
- Contact addresses never come from here: a post gives a handle, never an email address (PRD-v2 §8).
- A post's text is stored as quoted data, cut to 1,000 characters, and never logged at Info.
- Standalone mode, and every existing campaign and source test, keep working unchanged.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSearchMakesPeopleAndSignals`
- [ ] `TestSamePostTwiceIsOneSignal`
- [ ] `TestBusyEnvironmentRetriesAtRetryAt`
- [ ] `TestPostsCampaignNeedsABrowserChannelAndPhrases`
- [ ] `TestSourceQueuesOneSearchPerPhraseADay`
- [ ] `TestEnrolSkipsBrowserCampaigns`
- [ ] `TestStandaloneBuildsNoBrowserChannel`
- [ ] `make verify` is green.

## References
PRD v1 §5.5 and §6.1 · PRD-v2 §8 and §11.2 · architecture-fleet §16.5, §16.7–§16.9 and §16.11
