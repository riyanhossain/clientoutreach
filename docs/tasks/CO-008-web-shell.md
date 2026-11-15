---
id: CO-008
title: Dashboard shell, System, Costs and pause
milestone: R0
wave: 4
priority: P0
size: L
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-004, CO-005, CO-006]
owns: [internal/web/**]
---

## Context
The dashboard is a web page served on the owner's own computer. This task builds the server, the page frame every later screen uses, and the two screens that answer "is the bot alive?" and "what is it costing?". Read [architecture §8](../architecture.md#8-web), [PRD §7](../PRD.md#7-observability-dashboard) and [coding standards §7](../engineering/coding-standards.md#7-web).

## Target
`internal/web/server.go`, `internal/web/routes.go`, `internal/web/nav.go`, `internal/web/origin.go`, `internal/web/render.go`, `internal/web/system.go`, `internal/web/costs.go`, `internal/web/pause.go`, `internal/web/templates/`, `internal/web/static/`.

## Change
1. **Server.** `web.New(d Deps) *Server`, `(*Server).Handler() http.Handler`, `(*Server).ListenAndServe(ctx context.Context, addr string) error`. `ListenAndServe` refuses a non-loopback address and shuts down gracefully when the context ends. Routing uses the standard library's method-and-path patterns.
2. **`routes.go`.** Holds `type Deps struct` (for now: `DB *sql.DB`, `Settings *settings.Store`, `Log *actionlog.Log`, `Jobs *jobs.Queue`, `Clock clock.Clock`) and the route table. Both are append-only for later tasks.
3. **`nav.go`.** An ordered list of `{Label, Path string}` entries rendered in the page frame. Starts with System and Costs.
4. **Page frame.** One base template: navigation, a clearly visible "Paused" banner when `paused` is true with a Resume button, and a Pause button otherwise. Light and dark themes follow the system setting. All CSS and JavaScript are embedded; htmx is vendored into `static/` from its official release, with the version recorded in `static/VERSIONS.md`. No request leaves the machine when a page loads.
5. **Origin check.** Middleware on every `POST`: the `Origin` header (or `Referer` when `Origin` is absent) must match the server's own host and port; otherwise respond 403.
6. **`GET /system`.** Job counts by status, age of the oldest queued job, every schedule with last and next run, the last 20 failures, and uptime: the `uptime_spans` rows of the last 14 days with the gaps between them shown as "not running" periods.
7. **`GET /costs`.** Spend today against the daily budget; spend per day for 30 days as an inline SVG bar chart; spend by task and by model for the last 30 days; cost per qualified lead and per positive reply (30-day spend divided by the count of `lead.stage_changed` actions to `qualified` and to `positive`; show "—" when the count is zero).
8. **`POST /pause`, `POST /resume`.** Set `paused`, record `settings.changed` with key `paused`, redirect back.
9. **`GET /`** redirects to `/system` until CO-022 replaces it.
10. **Match the approved design** in [`design/`](../../design/README.md). Start `static/app.css` from `design/styles.css` (tokens, light and dark, and every component). The page frame is the shell in every design file; System is `design/out/system.html` and Costs is `design/out/costs.html`. Vendor the Geist font files (SIL Open Font License) into `static/` and record them in `static/VERSIONS.md`; the design files load Geist from the network only for convenience.

## Interfaces
- **Consumes:** `settings.Store`, `jobs.Queue.Stats`, `llm.SpendSince`, `actionlog.Log`, read-only SQL on `llm_calls`, `uptime_spans`, `actions`.
- **Produces:** `web.New`, `web.Deps`, `(*Server).Handler`, `(*Server).ListenAndServe`, a `render(w, r, name string, data any)` helper for later screens, the base template with a `content` block, and the registries `routes.go` and `nav.go`.

## Constraints
- Templates never mark lead, site, job-error or model text as safe HTML.
- No external URL may be loaded by any page (fonts, scripts, images).
- Money is shown in dollars with two decimals from `cost_micros`; times in the owner's local timezone.

## Ownership
May edit `internal/web/**`. After this task, `routes.go` and `nav.go` are shared registry files, and later screens own their own files under `internal/web/`.

## Acceptance
- [ ] `TestSystemPageShowsJobCountsAndSchedules` (via `httptest`).
- [ ] `TestSystemPageShowsUptimeGaps`: two spans four hours apart render one "not running" period.
- [ ] `TestCostsPageShowsSpendAgainstBudget`, and "—" for cost per qualified lead when there are none.
- [ ] `TestPostWithoutMatchingOriginIsForbidden`; `TestPauseSetsSettingAndRecordsAction`.
- [ ] `TestJobErrorTextIsEscaped`: a `last_error` of `<script>alert(1)</script>` appears escaped.
- [ ] `TestListenRefusesNonLoopback`.
- [ ] `TestTemplatesReferenceNoExternalURLs`: scan embedded templates and static files for `http://` and `https://` outside comments.
- [ ] Screenshots of System and Costs, light and dark, in the PR, each beside its design file.

## References
[architecture §8](../architecture.md#8-web) · [PRD §7.2](../PRD.md#72-screens) · [design](../../design/README.md)
