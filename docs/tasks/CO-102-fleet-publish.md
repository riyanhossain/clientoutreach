---
id: CO-102
title: The fleet turns publishing on and off and sets up networks
milestone: R5
wave: 32
priority: P0
size: M
area: fleet
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-094, CO-097]
owns: [internal/fleet/publish/**, internal/fleet/app/publish*.go, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go]
---

## Context
Publishing is off until the owner turns it on, and nothing after the install line may need a file edited or a command typed (PRD-v2 §3 anti-goals; invariant R5-8). Mastodon and LinkedIn need settings Postiz reads only from its environment. The fleet writes those settings into Postiz's config volume and restarts it, so the owner sets each network up on screen. For Mastodon, the fleet registers the app on the owner's server itself. Use the facts in `docs/runbooks/social-publishing.md` (CO-094). Names and rules: architecture-fleet §15.3 and §15.6.

## Target
The new package `internal/fleet/publish`; `(*fleet/app.App).Publisher`; the fleet's environment in `cmd/outreach/fleet.go`.

## Change
1. **`publish.New`, `State`, `On`, `Off`, `SetNetwork` and `UIURL`**, as in architecture-fleet §15.3. `Docker` is declared here and satisfied by `*fleet/docker.Client`.
2. **`On`** starts every container labelled `outreach.group=publishing`: the data stores first, then the workflow engine, then Postiz. **`Off`** stops them in reverse. Each records its fleet event (`publishing.started`, `publishing.stopped`). No other container is touched.
3. **`SetNetwork`:**
   - **Mastodon:** the server address must be https, a public host, and have no path. The fleet registers an app there with Postiz's callback on `http://127.0.0.1:7809` and the confirmed scopes, with no redirects, a timeout and a size limit. It then writes `MASTODON_URL`, `MASTODON_CLIENT_ID` and `MASTODON_CLIENT_SECRET`.
   - **LinkedIn:** it writes the two values the owner typed.
   - **The file:** `postiz.env` in `OUTREACH_PUBLISHING_DIR` is written atomically. It keeps the other network's lines, and only Postiz may read it.
   - It restarts Postiz when publishing is on, and records `publishing.network_set` with the network's name only.
4. **`State`** reports Installed (both variables set), On, the publishing containers, and per network whether it is set and when, never a value.
5. **`fleet/app`:** `Config` gains `PostizUI` and `PublishingDir` (append to `wire.go`, a shared registry file), and `(*App).Publisher()` returns the service. `cmd/outreach/fleet.go` reads `OUTREACH_POSTIZ_UI` and `OUTREACH_PUBLISHING_DIR`.

## Interfaces
- **Consumes:**
  - `fleet/docker.Client` (`List`, `Start`, `Stop`, `Restart`) and `fleet.Store.RecordEvent` (existing);
  - CO-094's Facts;
  - the label and volume from CO-097.
- **Produces:**
  - `publish.Docker`, `publish.Network`, `publish.NetworkState`, `publish.State`;
  - `publish.New`, `publish.Service` and its methods;
  - `fleet/app.Config.PostizUI` and `PublishingDir`, `(*fleet/app.App).Publisher`;
  - the three `publishing.*` fleet events.

## Constraints
- A client ID or secret never reaches `fleet.db`, an event, a page, a log or an error (invariant R5-6).
- The fleet controls containers only through the proxy, and only labelled ones (invariant 12).
- Never contact a real person, a real Mastodon server or a live account; tests use an `httptest` Mastodon fake and a fake Docker.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestOnStartsPublishingInOrderAndOffStopsIt`
- [ ] `TestOnlyPublishingContainersAreTouched`
- [ ] `TestMastodonAppIsRegisteredOnTheOwnersServer`
- [ ] `TestServerAddressMustBeHTTPSAndPublic`
- [ ] `TestSettingsFileKeepsTheOtherNetwork`
- [ ] `TestNetworkSecretsNeverInFleetDBOrEvents`
- [ ] `TestNotInstalledWithoutTheVariables`
- [ ] `make verify` is green.

## References
PRD-v2 §3, §11.1 and §12 · architecture-fleet §3, §10 (invariant 12) and §15 · docs/runbooks/social-publishing.md
