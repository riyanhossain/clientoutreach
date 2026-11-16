---
id: CO-041
title: First run and starting points
milestone: R2
wave: 13
priority: P0
size: M
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-037, CO-040]
owns: [internal/fleet/start/**, internal/fleet/app/connect.go, internal/fleet/app/connect_test.go, internal/fleet/web/server.go, internal/fleet/web/fleet.go, internal/fleet/web/fleet_test.go, internal/fleet/web/rows.go, internal/fleet/web/bot.go, internal/fleet/web/bot_test.go, internal/fleet/web/helpers_test.go, internal/fleet/web/botaddr_test.go, internal/fleet/web/templates/fleet.html, internal/fleet/web/templates/bot.html, internal/fleet/web/welcome.go, internal/fleet/web/welcome_test.go, internal/fleet/web/newbot.go, internal/fleet/web/newbot_test.go, internal/fleet/web/templates/welcome/**, internal/fleet/web/templates/newbot/**]
---

## Context
Someone who has never seen the product opens the address the installer printed. Within about ten minutes, without editing a file, they should have a bot with a job, a connected model and a way to send ([PRD-v2 §6.4 and §12.2](../PRD-v2.md#64-starting-points)). This task builds that first run and the starting points a new bot begins from. Read [architecture-fleet §11](../architecture-fleet.md#11-fleet-screens) and the [design README](../../design/README.md).

## Target
`internal/fleet/start/`, `internal/fleet/web/welcome.go`, the New bot handler and template.

## Change
1. **Starting points** as embedded data in `fleet/start`: the six in PRD-v2 §6.4. Each has a title, a one-line description, a goal, default daily caps, and the questions its brief asks, in the owner's words (for a freelancer: what you do, who hires you, where they are, work you can show). `start.All()` returns them in order; `start.Get(id)`.
2. **New bot** gains the "Start from" section, as `design/out/fleet-new-bot.html`. Choosing a starting point pre-fills the goal and shows that starting point's brief questions. Everything stays editable. "Start from nothing" shows the plain form.
3. **`GET /welcome`** as `design/out/fleet-welcome.html`, five steps:
   1. the rules every bot follows, in the design's words, with one button to continue;
   2. describe the job: the New bot form, creating the bot;
   3. connect a model: provider, key, the two models, daily budget, Test. Sent to the bot through `POST /fleet/v1/connections/model`;
   4. connect a way to send: the three ways with their limits, then the fields for the chosen way and Test, through `POST /fleet/v1/connections/mailbox`;
   5. done: a link to the bot's own dashboard. (The proposed strategy arrives with R4; until then this step says what the bot will do next and where approvals appear.)
4. **When it shows.** `GET /` redirects to `/welcome` while no bot exists. A bot whose `Summary.Setup` lacks a model or a sender shows "Finish setting up" on its row and its page, leading to the step it is missing.
5. **Skipping.** Steps 3 and 4 can be skipped; the step list shows what is done from `Summary.Setup`, never from a flag of its own.
6. **Errors** are in plain words and name the fix: "That key was refused. Check it was copied whole.", "Could not reach the bot. It may still be starting; try again in a moment."

7. **Passing connections through.** In a new file `internal/fleet/app/connect.go`, two exported `App` methods forward the model and mailbox connection bodies to a bot's `POST /fleet/v1/connections/model` and `/mailbox` with the existing `a.call` helper, and return the bot's `{ok, detail}`. No error, log line or event from them contains the body. In `fleet/web`, add only route lines to `server.go`, and the redirect and "Finish setting up" to the Fleet and bot screens.

## Interfaces
- **Consumes:** `fleet/app` (`CreateBot`, `Snapshot`), the instance's connection calls (CO-040), `fleetclient.Summary.Setup`.
- **Produces:** `start.All`, `start.Get`, `start.Point`, the `/welcome` routes, the "Start from" section.

## Constraints
- **Match the approved design:** `fleet-welcome.html` and `fleet-new-bot.html`.
- **The fleet never keeps a secret.** A key or password typed into the first run is passed to the bot in that request and is not stored, logged, or put in a redirect, a URL or an event.
- Nothing here weakens a guardrail; the rules shown in step 1 are information, with no switch beside them.
- The wording is for someone who is not an engineer: no container names, variable names or file paths on these screens.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestStartingPointsMatchThePRD`: six, in order, with the goals in PRD-v2 §6.4.
- [ ] `TestChoosingAStartingPointPrefillsGoalAndQuestions`; `TestStartFromNothingShowsPlainForm`.
- [ ] `TestRootRedirectsToWelcomeWithNoBots`, and not once a bot exists.
- [ ] `TestWelcomeCreatesBotThenConnectsModelAndMailbox`: against a fake instance, which receives each connection call once.
- [ ] `TestSkippedStepsShowAsNotDoneFromSummary`.
- [ ] `TestFinishSettingUpAppearsForIncompleteBot`.
- [ ] `TestFleetNeverStoresOrLogsSecrets`: known key and password; scan `fleet.db`, the captured logs, the events and every response.
- [ ] `TestFailedConnectionShowsPlainErrorAndKeepsOtherFields`: the secret field is empty again, the rest is kept.
- [ ] `TestWelcomeScreensNameNoContainersOrFiles`: no `bot-1`, `.env` or `secrets` in the rendered pages.
- [ ] Screenshots of steps 1, 3 and 4 and of New bot, light and dark, beside their design files.

## References
[PRD-v2 §6.4, §12.2](../PRD-v2.md#64-starting-points) · [architecture-fleet §7, §11](../architecture-fleet.md#11-fleet-screens) · [design](../../design/README.md)
