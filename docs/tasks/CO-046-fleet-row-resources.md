---
id: CO-046
title: The fleet's own row shows its CPU and memory
milestone: R3
wave: 17
priority: P2
size: S
area: fleet
difficulty: D1
profile: claude-sonnet
reviewers: []
depends_on: [CO-039]
owns: [internal/fleet/sampler/**, internal/fleet/web/**, docker-compose.yml, deploy/compose_test.go]
---

## Context
Follow-up #153, found by the R2 exit check. In the fleet screen's container table, each bot's row shows CPU and memory, but the fleet's own row shows a dash. One likely cause: the bots have fixed container names (`bot-1` … `bot-5`) and the fleet service has none, so Compose names it something like `outreach-fleet-1`, while the screen or the sampler looks for another name. Confirm the real cause before changing anything.

## Target
The sampler, the fleet screen's container table, and the Compose file if that's where the cause is.

## Change
1. Find why the fleet's row has no reading, and state the cause in the PR.
2. Make the fleet's own row show its CPU and memory like every other row, with the smallest change that fixes that cause. If it's the container name, give the fleet a fixed `container_name: fleet` in Compose, as the bots have.
3. Nothing else on the screen changes.

## Interfaces
- **Consumes:** `fleet/docker`, `fleet/sampler`.
- **Produces:** nothing new.

## Constraints
- Don't change how bot containers are sampled, named or controlled.
- If the fix needs a file outside `owns`, ask the coordinator.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestFleetRowShowsItsOwnCPUAndMemory`, with a fake Docker that lists the fleet container under the name Compose really gives it.
- [ ] If Compose changes, the existing Compose test still passes, and `docker compose config` shows the fleet's name.
- [ ] `make verify` is green.

## References
Follow-up #153 · architecture-fleet §3, §11.
