---
id: CO-092
title: The Publisher interface, the Postiz channel and a fake Postiz
milestone: R5
wave: 30
priority: P0
size: L
area: channel
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-089]
owns: [internal/channel/channel.go, internal/channel/postiz/**]
---

## Context
A bot publishes through Postiz's public API, one network at a time (PRD-v2 §11.1). Each network is a channel with its own name, health and stop state, so the guard's caps and channel stops work per network. The fake Postiz built here is what every later R5 test uses. The build never touches a real Postiz or a real social account. Names and rules: architecture-fleet §15.3 and §15.5.

## Target
`internal/channel/channel.go` (additions only), the new package `internal/channel/postiz`, and `internal/channel/postiz/postiztest`.

## Change
1. **Check Postiz's current public API documentation** (docs.postiz.com and the gitroomhq/postiz-app repository). Cite each fact in the PR with its source and the date you read it:
   - the base path and the `Authorization` header;
   - listing integrations, and the fields that mark one disabled or needing reconnection;
   - creating a post of type "now" for one integration, with each provider's settings type;
   - how to read a post's state and its published link;
   - the create-post rate limit and its error.

   If the API differs from architecture-fleet §15, ask before building around it.
2. **`channel`:** add `Post`, `PostOutcome` and `Publisher` exactly as in architecture-fleet §15.3. Nothing existing changes.
3. **`channel/postiz`:** `New(baseURL, sec, network, hc, c)`, a `Channel` per network, and `Accounts(ctx, baseURL, key, hc)`.
   - **`Publish`** reads `postiz_key` from the secrets store. It finds the one connected account for its network in that key's workspace, and creates a post of type "now" with the body. It returns Postiz's id for the post.
     - No key, no account, or more than one account: wrap `channel.ErrNotSent`, with a plain reason.
     - A 4xx answer, the rate limit included: wrap `ErrNotSent`.
     - A timeout, a reset or a 5xx: a plain error, meaning "unknown".
   - **`Outcome`** lists posts from `c.Now()` minus 48 hours to plus 1 hour (Postiz has no read of one post), finds the id, and maps its state to `pending`, `published` (with the link) or `failed` (with Postiz's error text). A missing id is `pending`.
   - **`Health`** is `disabled` without a key or without an account for the network, `stopped` when Postiz shows that account disabled, and `ok` otherwise. Postiz's public API has no "needs reconnecting" field; a needed sign-in shows up as a failed post (PM, 2026-12-01).
   - **Bounded:** a timeout per call, a size limit on every answer, no redirects. The key goes only to `baseURL`, in the header Postiz expects. No log line, error or action carries the key or a post's body.
4. **`postiztest`:** an `httptest` server that behaves like Postiz's public API for the calls above.
   - It keeps workspaces by key, each with accounts per network, and records every create call.
   - Tests can make it refuse, time out, disconnect an account, and set a post's outcome.
   - It never contacts anything.

## Interfaces
- **Consumes:** `channel.Channel`, `channel.Health`, `channel.ErrNotSent`, `secrets.Store.Get` (all existing).
- **Produces:** `channel.Post`, `channel.PostOutcome`, `channel.Publisher`; `postiz.New`, `postiz.Channel`, `postiz.Account`, `postiz.Accounts`; `postiztest.New`, `postiztest.Server` and its controls.

## Constraints
- `channel/postiz` imports no `settings`, `safety` or `posts`: it knows Postiz, not the bot's rules.
- Postiz's answers are untrusted: parse strictly, bound every string, and never follow a link it returns.
- Never contact a real person, a real Postiz or a live account; tests use the fake.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPublishCreatesOnePostOfTypeNowOnTheNetworksAccount`
- [ ] `TestPublishWithoutOneAccountIsNotSent` (none, or two)
- [ ] `TestRefusalIsNotSentAndTimeoutIsUnknown`
- [ ] `TestOutcomeReadsLinkAndFailure`
- [ ] `TestHealthStoppedWhenAccountIsDisabled`
- [ ] `TestAccountsListsOnlyThatKeysWorkspace`
- [ ] `TestKeyNeverInAnErrorOrLog`
- [ ] Every Postiz fact used is cited in the PR with a source and a date.
- [ ] `make verify` is green.

## References
PRD-v2 §11.1 and §15 · architecture §3.1 (`channel`) and §9 (invariant 1) · architecture-fleet §15.3 and §15.5
