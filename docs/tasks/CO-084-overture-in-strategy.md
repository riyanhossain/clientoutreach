---
id: CO-084
title: The strategist, campaigns and screens use Overture places
milestone: R4
wave: 27
priority: P0
size: M
area: strategy
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-074, CO-079, CO-080, CO-083]
owns: [internal/sources/osm/area*.go, internal/strategy/**, internal/campaign/sourceconfig*.go, internal/campaign/jobs*.go, internal/app/build.go, internal/web/strategy*.go, internal/web/templates/strategy/**, internal/web/campaigns*.go]
---

## Context
CO-083 builds the Overture reader and its `source.overture.fetch` job. This task lets an approved strategy use it:
- the strategist proposes Overture categories;
- applying the strategy copies them into the campaign;
- the campaign fans out one fetch per place;
- the screens show them.

It runs on Claude because it changes the strategist's prompts and what an approved strategy starts. Names and rules: architecture-fleet §14.

## Target
`internal/sources/osm/area.go`, `internal/strategy/`, `internal/campaign/sourceconfig.go`, `internal/campaign/jobs.go`, `internal/app/build.go`, the strategy screens and the campaign form, and their tests.

## Change
1. **`osm.Area` gains `BBox [4]float64`** (`json:"bbox,omitempty"`; west, south, east, north). `ResolveArea` fills it from Nominatim's `boundingbox`, which comes as `[south, north, west, east]` strings.
2. **`strategy.Where` gains `OvertureCategories []string`**, and `campaign.SourceConfig` gains `OvertureCategories []string` (`json:"overture_categories"`).
   - **Validation:**
     - each category must pass `overture.IsCategory`;
     - Overture categories need places;
     - a section needs at least one of: places with map or Overture categories, or pages.
   - **Prompts:** `strategy.propose` and `strategy.file` move to version 2 and list `overture.Categories()`. They prefer Overture categories for businesses that aren't shops or venues. Version 1's other rules are unchanged.
   - **`HandleApply`:**
     - copies the section's Overture categories into `SourceConfig`;
     - resolves a place whose `OSMAreaID` is 0 **or** whose `BBox` is zero, so places resolved before this task gain a box;
     - keeps the `next_place` and `ErrRateLimited` rules as they are.
3. **`campaign.HandleSource`:**
   - for an active campaign with Overture categories, one `source.overture.fetch {campaign_id, bbox, categories, evidence, fit}` per area with a non-zero `BBox`, dedupe key `overture:<campaign_id>:<area index>`;
   - `source.osm.fetch` only for areas when the map categories aren't empty;
   - everything else stays as CO-079 left it.
4. **Wiring:**
   - `app.Options` gains `OvertureCatalogURL string` (`""`: `overture.CatalogURL`).
   - In `wire.go`, a shared registry, build `overture.NewReader` with a plain `http.Client` with a 2-minute timeout, and register `HandleFetch` for `source.overture.fetch`.
5. **Screens:**
   - the strategy and strategy-edit screens show and edit "Overture categories" beside the map categories, with each problem beside its field;
   - the campaign form keeps a campaign's Overture categories when it is saved, as it keeps `StrategyID`.

## Interfaces
- **Consumes:** `overture.Categories`, `IsCategory`, `CatalogURL`, `NewReader`, `New`, `(*Source).HandleFetch` (CO-083); `strategy`, `campaign` and `osm` as merged.
- **Produces:** `osm.Area.BBox`, `strategy.Where.OvertureCategories`, `campaign.SourceConfig.OvertureCategories`, prompts `strategy.propose` and `strategy.file` version 2, and `app.Options.OvertureCatalogURL` (architecture-fleet §14.2).

## Constraints
- **Nothing runs until approved:** only `HandleApply`, for the approved version, turns Overture categories into a campaign.
- Version 1 and existing campaigns behave as today. A stored config without `overture_categories` queues no Overture fetch.
- Prompt changes raise the version; version 1's text stays, pinned by its test.
- Never contact a real person or a live account; tests use in-process fakes (Nominatim through `httptest`, `llmtest.NewFake`).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestResolveAreaKeepsBoundingBox`
- [ ] `TestUnknownOvertureCategoryIsAProblem`
- [ ] `TestApplyCopiesOvertureCategories`
- [ ] `TestApplyResolvesPlacesWithoutABox`
- [ ] `TestSourceQueuesOneOvertureFetchPerArea`
- [ ] `TestStrategyScreenShowsOvertureCategories`
- [ ] `TestCampaignEditKeepsOvertureCategories`
- [ ] `make verify` is green.

## References
PRD-v2 §8 · architecture-fleet §14 · CO-074, CO-079, CO-080, CO-083
