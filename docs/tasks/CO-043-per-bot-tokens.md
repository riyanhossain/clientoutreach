---
id: CO-043
title: Each bot holds only its own token
milestone: R2
wave: 14
priority: P0
size: M
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-038, CO-041]
owns: [internal/fleet/api/**, internal/fleet/app/**, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go, docker-compose.yml, .env.example, install.sh, scripts/fleet/**, deploy/**, docs/runbooks/fleet-install.md]
---

## Context
CO-038 found that on Docker Desktop and OrbStack a container can reach the host's `127.0.0.1`-published ports through `host.docker.internal`. Separate networks therefore don't keep bots apart. Today every bot holds the one shared `OUTREACH_FLEET_TOKEN`, so a compromised bot could call another bot's `/fleet/v1/configure` or `/fleet/v1/connections/*` and re-point its model provider, or call the fleet's internal API pretending to be another slot. This task gives each bot a token of its own (architecture-fleet §2, §6, §7, invariant 11). The dashboards are CO-044.

## Target
The fleet's internal API, the fleet's calls to instances, the Compose file and the installer.

## Change
1. **Tokens.** `install.sh` generates `OUTREACH_BOT_1_TOKEN` … `OUTREACH_BOT_5_TOKEN` (random, at least 32 bytes) in `.env`, keeping any that already exist on a re-run. An older shared `OUTREACH_FLEET_TOKEN` in `.env` is left unused.
2. **Compose.** `bot-N` gets `OUTREACH_FLEET_TOKEN=${OUTREACH_BOT_N_TOKEN}` and no other bot's token. The fleet gets all five `OUTREACH_BOT_N_TOKEN` and no shared token.
3. **Fleet internal API.** The bearer token identifies the slot (constant-time comparison against each). A missing or unknown token is 401. A body whose `Slot` is not the token's slot is 403 and writes nothing. `api.New` takes the five tokens instead of one.
4. **Fleet to instance.** Every call to `bot-N` (summary, configure, pause, resume, connections) uses `bot-N`'s own token.
5. **`outreach fleet`** requires all five tokens. A missing one is an error that names the variable, never a value. The fleet no longer reads `OUTREACH_FLEET_TOKEN`.
6. **Instances are unchanged.** An instance's `OUTREACH_FLEET_TOKEN` is simply its own token.
7. Update `docs/runbooks/fleet-install.md` and `.env.example` (names and comments only, no values).
8. **Connection calls through the fleet** (found by CO-041). In `a.call`, `ConnectModel` and `ConnectMailbox` may take up to 60 seconds, because a real model or mailbox test can take several seconds per model; every other call keeps its 5 seconds. A bot's 400 `{ok: false, detail}` is returned as that answer, so the owner sees the bot's own plain-words refusal rather than "Could not reach the bot". Neither change puts the request body in an error or log.

## Interfaces
- **Consumes:** `fleetclient` (unchanged), `fleet.Store`.
- **Produces:** the `OUTREACH_BOT_N_TOKEN` variables, `api.New` with per-slot tokens.

## Constraints
- A token never appears in a log line, an error, an event, a URL or git.
- Standalone mode (no fleet) is unchanged.
- No other fleet behaviour changes.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestAPITokenIdentifiesSlot`; `TestAPIRefusesUnknownToken`.
- [ ] `TestAPIRefusesSlotMismatch` for check, suppressions and contacts, each writing nothing.
- [ ] `TestFleetCallsEachBotWithItsOwnToken` (summary, configure, pause, connections).
- [ ] `TestFleetRequiresEveryBotToken`: the error names the missing variable.
- [ ] `TestComposeGivesEachBotOnlyItsOwnToken`, alongside the existing Compose test.
- [ ] `install.sh` run twice keeps the five tokens, and `shellcheck` is clean.
- [ ] Evidence in the PR, on the worker machine: from inside bot-1, `host.docker.internal:7802/fleet/v1/summary` with bot-1's token is 401; the fleet still reads both bots' summaries.
- [ ] `TestConnectionCallsAllowSlowTests` (a fake bot answering after 10 s with a fake clock or a short test seam; other calls still time out at 5 s) and `TestBotRefusalDetailReachesTheScreen`.
- [ ] `make verify` is green.
