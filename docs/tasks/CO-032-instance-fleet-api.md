---
id: CO-032
title: Bot name, goal and the instance's fleet API
milestone: R2
wave: 10
priority: P0
size: M
area: fleet
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-031, CO-033]
owns: [internal/summary/**, internal/web/fleetapi.go, internal/web/fleetapi_test.go, internal/web/origin.go, internal/web/origin_test.go, internal/settings/bot.go, internal/settings/bot_test.go, internal/safety/capat.go, internal/safety/capat_test.go, internal/web/leads.go, internal/web/leads_test.go, internal/web/channels.go, internal/web/channels_test.go]
---

## Context
The fleet screen shows each bot's work, cost and state, and the owner creates and pauses bots from it ([PRD-v2 §13](../PRD-v2.md#13-the-fleet-screen)). The fleet gets all of that by asking each instance. This task gives an instance its name and goal and the four calls the fleet makes. Read [architecture-fleet §7 and §8](../architecture-fleet.md#7-instance-api-the-fleet-calls-an-instance).

## Target
`internal/summary/`, `internal/web/fleetapi.go`, `internal/web/origin.go`, `internal/settings/bot.go`.

## Change
1. **Settings.** Keys `bot_name` and `bot_goal` with the defaults in architecture-fleet §8, and helpers `BotName(ctx)`, `BotGoal(ctx)`, `SetBot(ctx, name, goal string)` (plain strings: `fleetclient` imports `settings`). An unknown goal is rejected.
2. **`summary.Service.Now`** fills every field of `fleetclient.Summary` from the instance's own database:
   - `State`: `paused` when the `paused` setting is true, otherwise `running`.
   - `Today`: counts since the start of the owner's local day. `EmailCapacity` is `safety.Guard.EffectiveCap` for `email/first_contact`.
   - `NeedsYou`: pending approvals, urgent ones, inbound messages whose reply item is pending, unread alerts, unresolved sends.
   - `TokensToday`, `CostTodayMicros`, `Cost30dMicros` from `llm_calls`; `BudgetMicros` from settings.
   - `LeadSupply`: qualified leads with no enrolment, and tomorrow's effective cap, from `Guard.EffectiveCapAt` (new file `internal/safety/capat.go`; no other safety file changes).
   - `Senders`: until the sending pool exists (R3), the one email channel counts as `Healthy` when its state is `ok` and its ramp is finished, `Ramping` when `ok` and still ramping, `Paused` when stopped; zero when email is not set up.
   - `Setup`: `Model` is true when a model key is set and a model is chosen for scoring and drafting; `Sender` is true when the email channel has an address and a password. Until CO-040 lands, both read version 1's secrets file.
   - `LastError`: the newest `job.dead` or `channel.stopped` action in 24 hours, with a one-line text that contains no address or name.
3. **`/fleet/v1/` routes**, registered only when `OUTREACH_FLEET_TOKEN` is set, each requiring `Authorization: Bearer <token>` compared in constant time; otherwise 401:
   - `GET /fleet/v1/summary`;
   - `POST /fleet/v1/configure` with `fleetclient.Configure`: validates, then sets name, goal, identity, budget and the countries' use, recording `settings.changed`;
   - `POST /fleet/v1/pause` and `POST /fleet/v1/resume`.
4. **Host rule.** `checkOrigin` lets `/fleet/v1/` and `/healthz` through for any `Host`. Every other path keeps the loopback-host and same-origin rules unchanged.
5. **Goal on screen.** The last pipeline stage is labelled "Call booked" or "Signed up" by goal. With `grow_audience`, turning the email channel on is refused with a clear message.

## Interfaces
- **Consumes:** `fleetclient.Summary`, `fleetclient.Configure`, `fleetclient.Goal` (CO-033), `settings.Store`, `safety.Guard`, `llm.SpendSince`, `approval.Service.Counts`, `notify.Notifier.UnreadCount`.
- **Produces:** `summary.New`, `(*summary.Service).Now`, the `/fleet/v1/` routes, `settings.BotName`, `BotGoal`, `SetBot`.

## Constraints
- A summary holds counts and money only: no lead name, address, domain or message text, including in `LastError`.
- The token never appears in a log line or an error.
- With no token set, `/fleet/v1/` does not exist (404), so a standalone instance exposes nothing new.

## Ownership
May edit the paths in `owns` and the shared registry files. In `internal/web/leads.go` this task changes only the stage label; in `internal/web/channels.go` only the refusal to turn email on for `grow_audience`.

## Acceptance
- [ ] `TestSummaryCountsToday`, `TestSummaryNeedsYou`, `TestSummaryTokensAndCost`, `TestSummaryLeadSupply`, `TestSummarySenders`, each against a seeded database.
- [ ] `TestSummaryCarriesNoPersonalData`: seed leads and errors containing an address and a business name; the JSON contains neither.
- [ ] `TestFleetRoutesNeedToken`: no token, wrong token → 401; right token → 200.
- [ ] `TestFleetRoutesAbsentWithoutConfiguredToken`: 404.
- [ ] `TestFleetRoutesAnswerForContainerHost`: `Host: bot-1:7878` works on `/fleet/v1/summary` and is refused on `/`.
- [ ] `TestConfigureSetsNameGoalIdentityBudget` and `TestConfigureRejectsUnknownGoal`.
- [ ] `TestPauseAndResume`.
- [ ] `TestGoalLabelsLastStage`; `TestGrowAudienceCannotTurnEmailOn`.

## References
[architecture-fleet §7, §8](../architecture-fleet.md#7-instance-api-the-fleet-calls-an-instance) · [PRD-v2 §6, §13](../PRD-v2.md#6-bots)
