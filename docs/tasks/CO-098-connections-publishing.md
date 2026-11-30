---
id: CO-098
title: The bot's Postiz key and networks on the Connections screen
milestone: R5
wave: 31
priority: P0
size: M
area: web
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-091, CO-092, CO-093]
owns: [internal/web/connections_publishing*.go, internal/web/templates/settings/connections.html, internal/web/connections.go, internal/channel/postiz/accounts*.go]
---

## Context
Each bot publishes from its own Postiz workspace, with that workspace's key (invariant R5-6). The owner pastes the key into the bot's Connections screen, tests it, and chooses the networks the bot posts to and how many posts a week. The key is write-only, like every other key (architecture-fleet §8.1). This task also builds the bot's publishers, one per network, which the runner, the check and the screens use. Names and rules: architecture-fleet §15.

## Target
A Publishing panel on `GET /settings/connections`, as in `design/out/connections.html`; its handlers; and the publishers' wiring.

## Change
1. **The panel**, as designed:
   - the key, write-only: "Set on …", Replace and Test;
   - the accounts the test found per network;
   - the networks this bot posts to;
   - posts per week.
2. **Routes:**
   - `POST /settings/connections/publishing` saves the key (`secrets` `postiz_key`), `SetPublishNetworks` and `SetPostsPerWeek`.
   - `POST /settings/connections/publishing/test` lists accounts with `postiz.Accounts` at `config.Config.PostizAPI`.
   - A test with an empty key field reuses the kept key, and only for that address.
   - A network can be chosen only when the test finds exactly one connected account for it; otherwise the screen says why in plain words.
3. **Without `OUTREACH_POSTIZ_API`** the panel says publishing isn't set up on this machine, and points to the fleet's Publishing screen in plain words.
4. **Wiring:**
   - In `internal/app/wire.go`, when `config.Config.PostizAPI` is set, build `publishers`: one `postiz.Channel` per `settings.SocialNetworks()`, sharing the secrets store and a bounded `http.Client`.
   - Add `Deps.PostizAPI` and `Deps.Publishers` to `internal/web/routes.go`.

## Interfaces
- **Consumes:**
  - `settings.SocialNetworks`, `SetPublishNetworks`, `SetPostsPerWeek` and `config.Config.PostizAPI` (CO-091);
  - `postiz.New` and `postiz.Accounts` (CO-092);
  - `secrets.Store`, the Connections screen and `web.Gate` (existing);
  - `design/out/connections.html` (CO-093).
- **Produces:**
  - the routes above;
  - `web.Deps.PostizAPI` and `web.Deps.Publishers`;
  - the `publishers` map in `wire.go`;
  - the `postiz_key` secret.

## Constraints
- The key never appears in a page, a log, an action, an error or a URL, and goes only to `OUTREACH_POSTIZ_API`.
- Every `POST` passes the origin check (architecture §8).
- Plain words; no container names, file paths or variable names on screen.
- Never contact a real person or a live account; tests use the fake Postiz.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPostizKeyIsWriteOnly` (the page shows only that it is set and when)
- [ ] `TestTestListsOnlyThisWorkspacesAccounts`
- [ ] `TestNetworkWithoutExactlyOneAccountCannotBeChosen`
- [ ] `TestKeptKeyGoesOnlyToTheSavedAddress`
- [ ] `TestPostsPerWeekOutOfRangeRefused`
- [ ] `TestPanelWithoutPublisherSaysSo`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §11.1 and §12.2 · architecture §8 · architecture-fleet §8.1 and §15
