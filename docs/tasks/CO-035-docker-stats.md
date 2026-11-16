---
id: CO-035
title: Container control and resource sampling
milestone: R2
wave: 10
priority: P0
size: M
area: fleet
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-033]
owns: [internal/fleet/docker/**, internal/fleet/sampler/**]
---

## Context
The fleet screen shows each bot's CPU, memory and network use, and the owner starts and stops bots from it ([PRD-v2 §13](../PRD-v2.md#13-the-fleet-screen)). Both come from the Docker Engine API, which the fleet reaches only through a proxy that allows a handful of calls. Read [architecture-fleet §3, §4.1 and §5](../architecture-fleet.md#3-containers) and invariant 12.

## Target
`internal/fleet/docker/`, `internal/fleet/sampler/`.

## Change
1. **Read the Docker Engine API reference first** for listing containers, one-shot stats, start, stop and restart, and for how CPU percentage is derived from two readings. Name the API version you built against in the PR.
2. **`docker.Client`** over plain HTTP to `DOCKER_HOST` (`tcp://host:port`; a `unix://` path is also accepted for local runs). No Docker SDK dependency.
   - `List` returns only containers that carry an `outreach.role` label.
   - `Stats` asks for a one-shot reading and returns CPU in tenths of a percent of one core, memory in use (excluding file cache where the API reports it), and total bytes received and sent across the container's networks.
   - `Start`, `Stop`, `Restart` refuse, before any request, a name that `List` did not return.
3. **`sampler.Run(ctx)`**, every 15 seconds: list, read stats for each running container, store one `fleet.Sample` each. Once an hour, prune samples older than 7 days. A failed reading is logged once per container per minute and never stops the loop.
4. **`sampler.Latest()`** returns the newest in-memory reading per container, for the fleet screen, so the screen never queries the database for "now".

## Interfaces
- **Consumes:** `fleet.Store` (`AddSamples`, `PruneSamples`), `clock.Clock`.
- **Produces:** everything under `// fleet/docker` in architecture-fleet §4.1, `sampler.New`, `(*Sampler).Run`, `(*Sampler).Latest`.

## Constraints
- Only containers with the `outreach.role` label are ever read or controlled.
- No shelling out to the `docker` command.
- Tests use an `httptest` server that plays the Engine API; no test needs Docker.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestListReturnsOnlyLabelledContainers`.
- [ ] `TestStatsComputesCPUFromTwoReadings` with fixture JSON; a stopped container returns an error, not zeros.
- [ ] `TestStatsSumsNetworks`.
- [ ] `TestStartStopRestartRefuseUnlabelledContainer`: no request is sent.
- [ ] `TestSamplerStoresOneSamplePerRunningContainer` with a fake clock.
- [ ] `TestSamplerSurvivesAFailingContainer`.
- [ ] `TestSamplerPrunesAfterSevenDays`.
- [ ] `TestLatestReturnsNewestReading`.

## References
[architecture-fleet §3–§5](../architecture-fleet.md#3-containers) · Docker Engine API reference
