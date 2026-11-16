---
id: CO-036
title: The fleet service and bot lifecycle
milestone: R2
wave: 11
priority: P0
size: M
area: fleet
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-032, CO-033, CO-035]
owns: [internal/fleet/app/**, cmd/outreach/**]
---

## Context
This task assembles the fleet service: the command that starts it, the loop that asks every bot for its summary, and the steps that create, start, stop and pause a bot ([PRD-v2 §6.2](../PRD-v2.md#62-life-of-a-bot)). Read [architecture-fleet §1, §2, §3 and §7](../architecture-fleet.md#1-shape).

## Target
`internal/fleet/app/`, `cmd/outreach/main.go`.

## Change
1. **`outreach fleet`.** Loads `OUTREACH_FLEET_ADDR`, `OUTREACH_FLEET_API_ADDR`, `OUTREACH_FLEET_DATA_DIR`, `OUTREACH_FLEET_TOKEN` and `DOCKER_HOST` with the defaults in architecture-fleet §2. A missing token is an error. Opens `fleet.db`, starts the internal API listener, the sampler, the poller, and the main-screen listener (a placeholder page until CO-037), and stops cleanly on SIGINT or SIGTERM. The main screen keeps the loopback rule unless `OUTREACH_CONTAINER=1`.
2. **Poller.** Every 30 seconds, for each bot in the register whose container is running, `GET http://bot-<slot>:7878/fleet/v1/summary` with the token, and keep the newest answer in memory with the time it was read. An instance that fails three times in a row is marked unreachable and records `instance.unreachable`; the next success records `instance.reachable`. `app.Snapshot()` returns, per slot: the register row, the container state from Docker, the latest summary and its age, and the latest resource reading.
3. **Lifecycle.** The store already records `bot.created`, `bot.updated` and `bot.archived` inside `SaveBot` / `ArchiveBot` (architecture-fleet §5); this task records `bot.started` and `bot.stopped`, and never records the store's three again. Lifecycle calls run one at a time, so two creates never take the same free slot. The calls:
   - `CreateBot(ctx, name, goal, brief, identity, budget, countries)`: take a free slot, save the bot, start its container, wait up to 60 seconds for `/healthz`, then `POST /fleet/v1/configure`. If the container never becomes healthy, the bot stays in the register and the error says so; nothing is rolled back silently.
   - `StartBot`, `StopBot` (container), `PauseBot`, `ResumeBot` (the instance's `paused` setting), `PauseAll`, `ResumeAll`.
   - `ArchiveBot`: stop the container, archive the row. Its volume is left untouched.
4. **Docker client.** Use one `docker.Client` for the sampler and the lifecycle calls, and call its `List` once at start: `Start`, `Stop` and `Restart` refuse a name the last `List` did not return (CO-035).
5. **Empty slots.** At start, containers of slots with no bot in the register are stopped.
6. **First bot on upgrade.** If the register is empty and `bot-1`'s `/fleet/v1/summary` answers, slot 1 is registered from that summary's name and goal ("Bot 1" and `book_calls` when empty). This is how version 1's data becomes bot 1.

## Interfaces
- **Consumes:** `fleet.Store`, `fleet/api`, `fleet/docker`, `fleet/sampler`, `fleetclient.Summary`, `fleetclient.Configure`.
- **Produces:** `app.New`, `(*App).Run`, `(*App).Snapshot`, the lifecycle methods above, and the `fleet` command.

## Constraints
- The fleet never opens a bot's database or reads its secrets (invariant 11).
- The token is never logged.
- Tests run the app against in-process fake instances and a fake Docker API; no test needs Docker.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestFleetCommandRequiresToken`.
- [ ] `TestPollerKeepsLatestSummaryAndAge`.
- [ ] `TestInstanceUnreachableAfterThreeFailuresThenReachable`, with both events.
- [ ] `TestCreateBotStartsContainerWaitsHealthyAndConfigures`: the fake instance receives the name, goal, identity, budget and countries.
- [ ] `TestCreateBotReportsUnhealthyContainer`.
- [ ] `TestSixthBotIsRefused`.
- [ ] `TestPauseAllPausesEveryRunningBot`.
- [ ] `TestArchiveStopsContainerAndFreesSlot`.
- [ ] `TestEmptySlotsAreStoppedAtStart`.
- [ ] `TestExistingBotOneIsRegisteredOnFirstStart`.
- [ ] `TestRunStopsOnContextCancel`.

## References
[architecture-fleet §1–§3, §7](../architecture-fleet.md#1-shape) · [PRD-v2 §6.2](../PRD-v2.md#62-life-of-a-bot)
