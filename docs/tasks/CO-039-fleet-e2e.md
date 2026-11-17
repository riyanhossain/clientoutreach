---
id: CO-039
title: Fleet end to end
milestone: R2
wave: 16
priority: P0
size: M
area: integration
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-034, CO-037, CO-038, CO-040, CO-041, CO-043, CO-044]
owns: [internal/e2e/fleet_test.go, internal/e2e/fleet_harness_test.go, internal/e2e/fleet_fakes_test.go, internal/e2e/fleet_screens_test.go, internal/fleet/app/app.go, internal/fleet/app/poller.go, internal/fleet/app/export_test.go, internal/fleet/sampler/sampler.go]
---

## Context
Each piece of the fleet has its own tests. This task proves the pieces work together and is the **R2 exit**: two bots run side by side, a stop request to one stops the other, and the fleet screen shows each one's work, cost, CPU and memory ([PRD-v2 §16](../PRD-v2.md#16-releases)). Read [architecture-fleet §9 and §10](../architecture-fleet.md#9-how-a-send-changes).

## Target
`internal/e2e/fleet_test.go`, `internal/e2e/fleet_harness_test.go`, and wiring fixes in the shared registry files.

## Change
1. **Harness.** In one test process: a real fleet service (`fleet/app`) on a temp `fleet.db` with a fake Docker API, and two real instances built through `internal/app` with the existing e2e seams (fake clock, fake model, `emailtest` servers), each with its own database, slot, its own token (CO-043) and owner key (CO-044), and `fleetclient` pointed at the fleet's internal API. The fleet holds the five bot tokens and keys, and its screens are built with `fleetweb.New(app, clock, keys, rt)`, where `rt` routes `bot-N:7878` to the in-process instance N. Every screen request carries the owner cookie, as the owner's browser would.
2. **Scenario 1, a stop reaches every bot.** Bot 1 emails a lead; the lead replies "stop". After bot 1's next sync, bot 2 finds the same business and never emails it: its send is blocked with `fleet_suppressed` and the address is on bot 2's local list.
3. **Scenario 2, one bot per person.** Bot 1 emails a lead. Bot 2 qualifies the same business the same day and is blocked with `fleet_held`, which ends that enrolment (architecture-fleet §9). Thirty-one days later with no reply, bot 2's guard is allowed a first contact to that lead; with a reply, it is still `fleet_held` after ninety days. (Re-enrolling a lead whose hold has lapsed is follow-up #150.)
4. **Scenario 3, fail closed.** The fleet's internal API is stopped. Neither bot sends; both record `fleet_unreachable`. When it returns, sending resumes at the normal pace with no burst.
5. **Scenario 4, the fleet screen.** After both bots have worked, `GET /` on the fleet shows two rows whose sent, replies, needs-you, token and cost figures equal each instance's own summary, totals that equal their sum, and CPU and memory from the fake Docker readings.
6. **Scenario 5, create and pause.** Creating a third bot through the fleet starts a container (fake), configures the instance, and shows it on the screen. "Pause all sending" stops sends on every bot until resumed.
7. **Scenario 6, the first run.** On an empty fleet, `GET /` redirects to `/welcome`; creating a bot from the "Freelancer finding clients" starting point, connecting a model (fake provider) and a mailbox (`emailtest`) through the screens leaves a bot whose summary reports both connections, with no key or password in `fleet.db`, the logs or any response.
8. **Scenario 7, version 1 data.** An instance started on a copy of a version 1 database with three local do-not-contact entries, and a version 1 secrets file (so its summary reports it set up, which is what lets the fleet adopt it), joins the fleet; after its first sync the fleet holds those entries and the bot is registered in slot 1.
9. **Scenario 8, bots are strangers.** Bot 1's token is refused by bot 2's `/fleet/v1/summary` (401) and by the fleet's API when its body names slot 2 (403, nothing written). Without the owner cookie, the fleet's screens and a bot's port answer 403. Through bot 2's port with the owner cookie, bot 2's dashboard opens and bot 2 receives only its own key.
10. **Fix what the scenarios expose** in the shared registry files. A defect inside another package is reported to the PM as a follow-up with the failing scenario, not fixed here.

## Interfaces
- **Consumes:** every R2 package through `internal/app` and `internal/fleet/app`.
- **Produces:** the fleet end-to-end suite.

## Constraints
- No real email, mailbox, model, map service or Docker daemon is contacted. The suite passes on CI with no secrets and no network.
- The suite runs in under two minutes and never sleeps; it drives the fake clock.
- The version 1 end-to-end suite still passes unchanged.

## Ownership
May edit the paths in `owns` and the shared registry files. Any test seam needed in `internal/fleet/app` is requested from the coordinator, not added here.

## Acceptance
- [ ] `TestStopRequestReachesEveryBot`.
- [ ] `TestOneBotPerPersonForThirtyDays`.
- [ ] `TestBotsDoNotSendWhenFleetIsDown`, including no burst on return.
- [ ] `TestFleetScreenMatchesInstanceSummaries`.
- [ ] `TestCreateBotAndPauseAll`.
- [ ] `TestFirstRunProducesAConnectedBotWithoutLeakingSecrets`.
- [ ] `TestVersionOneDataJoinsTheFleet`.
- [ ] `TestEveryFleetSendWasAllowedByTheFleet`: every message the fake SMTP servers received has a matching allowed check in the fleet's log of answers (add the smallest hook the harness needs to record them).
- [ ] `go test -race ./internal/e2e/...` passes in under two minutes.
- [ ] The PR lists every wiring fix made and every defect reported as a follow-up.

## References
[PRD-v2 §16](../PRD-v2.md#16-releases) · [architecture-fleet §9, §10](../architecture-fleet.md#9-how-a-send-changes)
