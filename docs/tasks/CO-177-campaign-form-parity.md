---
id: CO-177
title: The campaign screen does everything today's campaign form does
milestone: R8
wave: 52
priority: P0
size: M
area: web
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-161, CO-169]
owns: [internal/api/campaigns*.go, internal/api/places*.go, web/src/routes/campaigns/**]
---

## Context
CO-169 (#506) found that the campaign screen from CO-161 (#476) cannot set where a campaign finds its leads, and it is short of today's form in other ways too. The old form (`internal/web/campaigns_form.go`, `internal/web/campaigns.go`, `internal/web/templates/campaigns/campaign.html`) has these fields:
- name, segment, channel, status, daily cap and minimum score;
- **areas**, with a place search (`findArea`, which calls `OSM.ResolveArea` with a town and a country);
- **categories**;
- **phrases**, for a campaign whose source is posts;
- **steps**, each with its day and brief, which can be added, edited and removed;
- **variants** (angles);
- **countries**.

On the new screen, steps are read-only, a new campaign gets one step only, and there are no areas, place search, categories or phrases. CO-170 deletes the old form once this task has merged, so read it while it is still on main.

## Target
The campaign API and screen.

## Change
1. **Field-by-field parity.** List every field and rule of the old form and template (the defaults, the warnings, the refused-save messages, and "changing a step or angle sends the campaign back to review all") and make the screen and API do each one. Put the checklist in the PR.
2. **Place search:** `POST /api/agents/{id}/places/find` with `{place, country}`. Through `svc.OSM.ResolveArea`, exactly as `findArea` does, it answers the area found, or the field error the old form showed ("Enter a town or city to find.", "No place called … was found in …"). The screen adds the area to the campaign's list, and each area can be removed. Areas, categories and phrases save through the existing campaign `source_config`.
3. **Steps:** add, edit and remove steps (day and brief) on create and on edit, with the same checks as today.
4. **Phrases**, for a campaign whose source is posts, as today.

## Constraints
- Tests use the existing OSM test fakes (`internal/sources/osm` has a fixture server). No real Nominatim or Overpass call.
- The agent ID comes from `agentOf`. A campaign ID from the path must be a whole number (coding standards §10).
- Files stay under 400 lines and functions under 60. Reuse main's helpers in package api.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPlaceFindAsToday` (found, not found, empty place, unknown country) and a cross-agent test for the new route.
- [ ] `TestSaveCampaignKeepsAreasCategoriesAndPhrases` and `TestCampaignStepsEditableAsToday`.
- [ ] Vitest for the step and area list logic.
- [ ] Screenshots at 1440 px (light and dark) and 390 px of the campaign editor with areas, the place search, categories and several steps.
- [ ] The PR's parity checklist covers every field of the old form.
- [ ] `make verify` is green.

## References
CO-161 #476 · CO-169 #506 · `internal/web/campaigns_form.go`
