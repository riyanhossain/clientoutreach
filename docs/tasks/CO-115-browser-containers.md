---
id: CO-115
title: Browser containers on their own networks
milestone: R6
wave: 37
priority: P0
size: M
area: security
difficulty: D4
profile: agy-neon-xhigh
reviewers: []
depends_on: [CO-110]
owns: [docker-compose.yml, .env.example, install.sh, deploy/compose_test.go, deploy/install_test.go, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go, internal/fleet/app/instance.go, internal/fleet/app/instance_test.go, internal/fleet/app/app.go, internal/fleet/app/app_test.go, internal/fleet/web/server.go, internal/fleet/web/proxy.go, internal/fleet/web/botaddr_test.go, docs/runbooks/fleet-install.md]
---

## Context
Bots are strangers (invariant 11): a bot must not reach a browser, and a browser, which loads pages from anywhere, must not reach a bot or drive the fleet. Each browser therefore gets a network shared only with the fleet, and the fleet refuses requests from browser addresses, as it does for bots. As CO-038 found, networks are defence in depth and not the boundary: on some runtimes a container reaches the host's published ports through `host.docker.internal`. Credentials are the boundary, here the view key that only the fleet adds (§16.2), and the owner key for every screen (CO-044). Until CO-121 merges, the fleet doesn't stop unused browser containers, which is expected on development machines. Names and rules: architecture-fleet §3 and §16.2.

## Change
1. **Compose:** `browser-1` … `browser-5`, as in §16.2, built from `deploy/browser`:
   - `container_name`, the labels, `browser-N-net`, the `browser-N-data` volume;
   - the memory limit and shared memory CO-110 proposed, and its hardening;
   - `OUTREACH_VIEW_KEY: ${OUTREACH_BROWSER_N_KEY:?…}` and `TZ`;
   - restart unless stopped, and no `ports`.

   The fleet joins every browser network, gets all five keys, and starts after the browsers, as it does after the bots.
2. **`install.sh`** writes `OUTREACH_BROWSER_1_KEY` … `OUTREACH_BROWSER_5_KEY`, 32 random bytes in hex each, kept on a re-run that only adds what is missing. Add them to `.env.example`.
3. **The fleet** reads the five keys into `fleetweb.Keys.Browsers` and refuses to start without any of them, as it does for the bots' keys. A key never appears in a log, an error or a page.
4. **`(*App).IsBrowserAddr`:** every address of a container labelled `outreach.role=env`, from the Docker listing, as `IsBotAddr` does for bots. The main screen's listener and the internal API both answer 403 to a browser's address.
5. **`docs/runbooks/fleet-install.md`:** what the browser containers are, the memory each needs when running, and that each stays stopped until an environment uses it.

## Interfaces
- **Consumes:** CO-110's image contract (ports, `/data`, `OUTREACH_VIEW_KEY`); `docker.Container.IPs` and `Labels`; `refuseBots`; `fleetweb.Keys`; `install.sh`'s key writer.
- **Produces:** the services `browser-1` … `browser-5`, the networks `browser-N-net`, the volumes `browser-N-data`; `OUTREACH_BROWSER_N_KEY`; `fleetweb.Keys.Browsers`; `(*fleetapp.App).IsBrowserAddr`.

## Constraints
- No browser publishes a port, no bot joins a browser network, and the Docker proxy's rules don't change (invariants 12 and 13).
- Standalone mode, version 1 and every existing test keep working unchanged.
- Nothing may depend on macOS or on one Docker runtime.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestNoBrowserPublishesAPort`, `TestEachBrowserNetworkHoldsOnlyItsBrowserAndTheFleet`, `TestNoBotJoinsABrowserNetwork`
- [ ] `TestInstallWritesBrowserKeysOnceAndKeepsThem`
- [ ] `TestFleetRefusesToStartWithoutBrowserKeys`
- [ ] `TestBrowserAddressIsRefusedOnBothListeners`
- [ ] Evidence on the worker machine after `docker compose up`: from `bot-1`, `browser-1` can't be reached by name or by address; from `browser-1`, the fleet's screens and internal API answer 403; through `host.docker.internal` from `browser-1`, every screen asks for the owner key.
- [ ] `make verify` is green.

## References
PRD-v2 §11.3 and §12 · architecture-fleet §2, §3, §10 and §16.2
