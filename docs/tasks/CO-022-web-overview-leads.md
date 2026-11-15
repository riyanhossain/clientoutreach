---
id: CO-022
title: Overview and Leads screens
milestone: R1
wave: 5
priority: P1
size: L
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-008, CO-011, CO-012, CO-013, CO-017]
owns: [internal/web/overview*.go, internal/web/leads*.go, internal/web/templates/overview/**, internal/web/templates/leads/**, internal/web/server_test.go, internal/leads/csv.go, internal/leads/csv_test.go, internal/leads/sourceref_test.go]
---

## Context
The Overview answers "anything I need to do?" at a glance; the Leads screen answers "why did the bot do that?" for any single lead ([PRD §7.2](../PRD.md#72-screens), [§7.3](../PRD.md#73-overview-sketch)). Read [architecture §8](../architecture.md#8-web) and [coding standards §7](../engineering/coding-standards.md#7-web).

## Target
`internal/web/overview.go`, `internal/web/leads.go`, `internal/web/leads_import.go`, `internal/web/templates/overview/`, `internal/web/templates/leads/`.

## Change
1. **`GET /`** (replacing the redirect from CO-008), laid out as the sketch in PRD §7.3:
   - **Funnel** for the last 7 or 30 days (a toggle): leads that reached each stage in the period, counted from `lead.stage_changed` actions (plus `lead.found` for the first column), with the conversion between neighbouring stages. A percentage is shown only when its denominator is at least 20; below that, show the two counts and "too few to say".
   - **Needs you:** pending approvals, urgent approvals, unread alerts, stopped channels, unresolved sends. Each links to its screen.
   - **Channels:** per channel with any activity: contacted, replied and positive in the period, status and reason, today's sends against today's cap.
   - **Model spend today** against the budget.
2. **`GET /leads`.** A table (name, country, segment, stage, score, source, updated) with filters for stage, segment, country and a search box, 50 per page.
3. **`GET /leads/{id}`.** The lead's fields, identities (marking published ones), score with its reason, the latest site check's findings, and a **timeline**: every action for the lead and every message, newest first, each with time, type, result and reason. Message bodies are shown in full, escaped, in a collapsed block.
4. **`POST /leads/{id}/stage`.** Moves the lead with cause `manual: <note>`. Show the service's error (for example leaving `do_not_contact`) next to the control.
5. **`POST /leads`** adds one lead by hand (name required; website, email, country, city, segment) through `leads.Upsert` with source `manual`. `SourceRef` comes from `leads.SourceRef`, as in `ImportCSV` (the normalised email, else the normalised website, using host plus path on a shared platform), falling back to the lower-cased, trimmed name, because `(source, source_ref)` is unique and `Upsert` requires both. **`POST /leads/import`** uploads a CSV (maximum 5 MB) and shows created, merged and skipped counts with the line and message for each skipped row.
6. Append Overview and Leads to `nav.go`, the routes to `routes.go`, and `Leads`, `Guard`, `Approvals`, `Notifier` to `Deps`.

## Interfaces
- **Consumes:** `leads.Service`, `actionlog.Log`, `message.Store.ListByLead`, `sitecheck.Latest`, `safety.Guard` (`Unresolved`, `ChannelState`), `settings.Store.CapFor`, `approval.Service.Counts`, `notify.Notifier.UnreadCount`, `llm.SpendSince`.
- **Produces:** the Overview and Leads routes in architecture §8.

## Constraints
- **Match the approved design:** `overview.html`, `leads.html` and `lead.html` in `design/out/` ([design README](../../design/README.md)). Layout, wording, the sequence strip and the tokens come from there. Where the design and this task's Acceptance differ, Acceptance wins; say so in the PR.
- Lead names, site findings, reasons and message bodies are untrusted text and are always escaped.
- No percentage without its counts beside it ([PRD §7.4](../PRD.md#74-the-improvement-loop)).
- Read-only SQL is allowed for the dashboard queries; every change goes through a package.

## Ownership
May edit the paths in `owns` and the shared registry files. Replacing the `GET /` line in `routes.go` is allowed for this task.

## Acceptance
- [ ] `TestOverviewFunnelCountsStageChangesInPeriod`.
- [ ] `TestOverviewHidesPercentageBelowTwentyLeads`: 9 of 15 shows counts and "too few to say"; 30 of 60 shows 50%.
- [ ] `TestOverviewNeedsYouLinksAndCounts`.
- [ ] `TestOverviewShowsChannelStatusAndCap`.
- [ ] `TestLeadsListFiltersAndPaginates`.
- [ ] `TestLeadDetailTimelineOrdersActionsAndMessages`.
- [ ] `TestManualStageMoveRecordsCause`; `TestLeavingDoNotContactShowsError`.
- [ ] `TestAddLeadByHand`; `TestCSVImportShowsSkippedRows`; `TestCSVImportRejectsOversizeUpload`.
- [ ] `TestLeadTextIsEscaped`: a lead named `<img src=x onerror=alert(1)>`.
- [ ] Screenshots of Overview, Leads and one lead's detail, light and dark, in the PR, each beside its design file.

## References
[PRD §7.2–§7.4](../PRD.md#72-screens) · [architecture §8](../architecture.md#8-web)
