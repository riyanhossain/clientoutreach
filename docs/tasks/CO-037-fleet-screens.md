---
id: CO-037
title: Fleet screens
milestone: R2
wave: 12
priority: P0
size: L
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-036]
owns: [internal/fleet/web/**, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go, internal/fleet/app/poller.go, internal/fleet/app/app_test.go, internal/settings/countries_seed.go, internal/settings/countries_seed_test.go, internal/web/static/app.css, internal/web/templates/base.html, internal/web/render.go, internal/web/render_test.go, internal/web/origin.go, internal/web/origin_test.go]
---

## Context
The main screen of version 2 answers: is every bot alive, what did each get done, what is each costing, and what needs me? ([PRD-v2 §13](../PRD-v2.md#13-the-fleet-screen)). The designs are finished and approved. Read [architecture-fleet §11](../architecture-fleet.md#11-fleet-screens) and the [design README](../../design/README.md).

## Target
`internal/fleet/web/`, and the product mark area of the instance's `base.html`.

## Change
1. **Server.** In `cmd/outreach/fleet.go`, pass the fleet's screens to `app.Run(ctx, screen)` in place of CO-036's placeholder, and change nothing else in that file. `web.New(app *fleetapp.App, …)` with the routes in architecture-fleet §11 except `/welcome` (CO-041), and the same stylesheet and fonts: reuse the instance's embedded static files; do not copy them.
   - **One gate (invariant 14).** Export the instance's origin middleware as `web.Gate` without changing what it does, and put every fleet route behind it. No fleet handler decides for itself who may see it.
2. **`GET /`** as `design/out/fleet.html`: the title line with the fleet's one finding, the five-figure strip, the Bots table (one row per bot, a last row offering a free place), "Needs you" across bots, the stack-memory chart for 24 hours, and the Containers table with its total row.
   - Every figure comes from `app.Snapshot()`; totals are summed from the rows shown.
   - A bot whose summary is older than 2 minutes shows its last figures in grey with "last heard HH:MM". An unreachable or stopped bot shows its state and dashes, never zeros.
   - "Short" appears on Leads ready when it is below tomorrow's capacity.
   - The finding in the title line is, in order of priority: something stopped; a bot short of leads; otherwise the count waiting on the owner.
3. **`GET /bots/{slot}`** as `design/out/fleet-bot.html`. The Mailboxes card shows the single email channel until the sending pool exists; the Environment card shows the empty state.
4. **`GET /bots/new`, `POST /bots`** as `design/out/fleet-new-bot.html`, without the "Start from" section, which CO-041 adds. Put the handler in `internal/fleet/web/newbot.go` and its template under `templates/newbot/`, so CO-041 can extend them. Validation errors keep the entered values. At least one country is required (`configure` refuses an empty list, architecture-fleet §7). When no place is free, the page says so and offers no form.
5. **Controls.** Pause, resume, start, stop per bot, and pause-all and resume-all, each a `POST` that redirects back and shows the result.
6. **`GET /needs-you`** and **`GET /resources`**: the "Needs you" list in full, and one CPU and one memory chart per container for 24 hours or 7 days.
7. **Inside a bot.** When `OUTREACH_FLEET_URL` is set, an instance's page frame shows the bot's name under the product mark and an "All bots" link to the fleet's address (`OUTREACH_FLEET_PUBLIC_URL`, default `http://127.0.0.1:7878/`), as in `design/out/overview.html`.
8. Charts are inline SVG drawn on the server, as on the existing screens.

## Interfaces
- **Consumes:** `fleet/app` (`Snapshot`, lifecycle), `fleet.Store.Samples`, the instance's embedded static files and `render` helper.
- **Produces:** the fleet routes in architecture-fleet §11.

## Constraints
- **Match the approved design:** `fleet.html`, `fleet-bot.html` and `fleet-new-bot.html` in `design/out/`. Where the design and Acceptance differ, Acceptance wins; say so in the PR.
- Bot names and briefs are the owner's text and are still escaped.
- No page loads anything from the network.
- The fleet screen shows counts only; anything about a single lead is one click away, inside the bot's own dashboard.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestFleetPageShowsEachBotRowAndTotals`: totals equal the sum of the rows.
- [ ] `TestStaleSummaryIsGreyWithLastHeard`; `TestStoppedBotShowsDashesNotZeros`.
- [ ] `TestShortOfLeadsIsFlaggedAndLeadsTheFinding`.
- [ ] `TestFreePlaceRowAndNoFormWhenFull`.
- [ ] `TestNewBotValidationKeepsValues`; `TestCreateBotRedirectsToItsPage`.
- [ ] `TestControlsPostAndRedirect`; `TestPostsRequireMatchingOrigin`.
- [ ] `TestResourcesPageDrawsOneChartPerContainer`.
- [ ] `TestInstanceFrameShowsBotNameAndAllBotsLinkOnlyInAFleet`.
- [ ] `TestBotNameIsEscaped`.
- [ ] Screenshots of Fleet, one bot and New bot, light and dark, each beside its design file.

## References
[PRD-v2 §13](../PRD-v2.md#13-the-fleet-screen) · [architecture-fleet §11](../architecture-fleet.md#11-fleet-screens) · [design](../../design/README.md)
