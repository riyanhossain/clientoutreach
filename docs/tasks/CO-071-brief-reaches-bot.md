---
id: CO-071
title: The brief and starting point reach the bot; the fleet's search shapes
milestone: R4
wave: 24
priority: P0
size: M
area: fleet
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-064]
owns: [internal/fleetclient/**, internal/settings/brief*.go, internal/web/fleetapi*.go, internal/fleet/start/**, internal/fleet/app/lifecycle*.go, internal/fleet/web/server.go, internal/fleet/web/helpers_test.go, internal/fleet/web/newbot*.go, internal/app/fleet.go, internal/app/fleet_test.go]
---

## Context
The brief never reaches the bot. It is stored only in the fleet's `bots.brief`: `fleetclient.Configure` (`types.go:76-82`) has no brief, and `settings/defaults.go` has no key for one, so the bot can't plan from it. The starting point's typical first channel (PRD-v2 §6.4) doesn't reach it either. This task carries both to the bot. It also lays down the fleet's search shapes, so that CO-078 (the fleet side) and CO-079 (the bot side) don't meet in `fleetclient`. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/fleetclient/types.go`, `internal/fleetclient/client.go`, `internal/settings/brief.go`, `internal/web/fleetapi.go`, `internal/fleet/start/start.go`, `internal/fleet/app/lifecycle.go`, `internal/fleet/web/server.go`, `internal/fleet/web/newbot.go`, `internal/app/fleet.go`, and their tests.

## Change
1. **`fleetclient`:**
   - `Configure.Brief` and `Configure.StartHint`.
   - `Summary.Strategy{Approved bool; Waiting int}`: the type only; CO-081 fills it.
   - `SearchRequest`, `SearchHit`, `SearchResult` and `ErrRateLimited`.
   - `(*Client).Search` posts to `/api/v1/search` with `Slot` set from the client, as `Check` does. A 401 is `ErrUnauthorized`, a 429 is `ErrRateLimited`, any 5xx (503 included) and every transport failure are `ErrUnreachable`, and any other 4xx is a plain error naming the status. It never retries.
2. **Settings:** `BotBrief`, `SetBotBrief` and `BotStartHint` in `brief.go`. Append `bot_brief` and `bot_start_hint` (both empty strings) to `lookupKey` in `defaults.go`, a shared registry file.
3. **The instance's configure call** (`web/fleetapi.go`) stores `Brief` and `StartHint` in its one transaction, each with its `settings.changed` action (`by: fleet`), and nothing changes when the rest is refused.
4. **`fleet/start`:** `Point.Hint` for every starting point: one line for the strategist, from PRD-v2 §6.4's "Typical first channel" (for "Start from nothing", that the owner chooses).
5. **`fleet/app.CreateBot`** gains `hint` after `brief`, and sends `Configure{…, Brief: brief, StartHint: hint}`. The `App` interface in `fleet/web/server.go` and its fake in `helpers_test.go` follow. `newbot.go` passes the chosen point's `Hint`; the first run's job step uses the same `create`, so it does too.
6. **`app.fleetClient() (*fleetclient.Client, error)`** in `app/fleet.go` returns nil, nil when `OUTREACH_FLEET_URL` is unset, and the same errors `fleetOptions` gives today otherwise. `fleetOptions` builds on it, and CO-079 gives sources/web the same client.

## Interfaces
- **Consumes:** `settings.Store`, the configure route of CO-032, `fleet/app.CreateBot`.
- **Produces:** `Configure.Brief`, `Configure.StartHint`, `Summary.Strategy`, `SearchRequest`, `SearchHit`, `SearchResult`, `ErrRateLimited`, `(*Client).Search`, `settings.BotBrief`, `SetBotBrief`, `BotStartHint`, `Point.Hint`, `CreateBot`'s `hint`, `app.fleetClient`.

## Constraints
- Additive: every existing test passes. The instance refuses unknown configure fields; both sides ship in one image, so the change lands whole.
- The brief and hint are the owner's words: never logged at Info, and an action names only the key.
- Standalone still works: with no `OUTREACH_FLEET_URL`, nothing here changes how the bot runs.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestConfigureStoresBriefAndHint`
- [ ] `TestNewBotSendsBriefAndHint`
- [ ] `TestEveryStartingPointHasAHint`
- [ ] `TestClientSearchMapsStatuses`
- [ ] `TestFleetClientNilWhenStandalone`
- [ ] `make verify` is green.

## References
PRD-v2 §6.1, §6.4 and §8 · architecture-fleet §2, §4.1, §6 and §14
