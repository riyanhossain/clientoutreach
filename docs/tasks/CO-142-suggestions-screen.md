---
id: CO-142
title: The Suggestions screen with the weekly review, evidence and Apply
milestone: R7
wave: 45
priority: P0
size: M
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-131, CO-132, CO-134, CO-137, CO-138]
owns: [internal/web/suggestions*.go, internal/web/templates/suggestions/**]
---

## Context
This is where the owner reads the weekly review and applies a suggested change from its evidence: R7's "done when" (PRD-v2 §16). Names and rules: architecture-fleet §17.

## Change
1. **`GET /suggestions`**, as in `design/out/suggestions.html`:
   - the latest review (`FindLatestReview`): each campaign's week and trend in words, the experiments, quality and notes;
   - each open suggestion: what it changes (the angle retired, or the new brief or angle in full); its evidence (counts, rates with their ranges, the window, the campaign and angles); Apply and Dismiss;
   - past decisions, with their dates and outcomes.
2. **`POST /suggestions/{id}/apply`** calls `Apply`.
   - On success it says what changed, and that the campaign is back to review all, so its next sequences wait for the owner.
   - `ErrStale`: "This campaign changed after the suggestion was made, so it wasn't applied."
   - `ErrNotOpen`: the suggestion was already decided.
3. **`POST /suggestions/{id}/dismiss`** calls `Dismiss`.
4. The routes in `routes.go` and "Suggestions" in `nav.go`.

## Interfaces
- **Consumes:** from CO-134, `web.Deps.Improve`, `improve.Service.List`, `Get`, `Dismiss`, `Suggestion`, `Evidence` and `ErrNotOpen`. From CO-138, `FindLatestReview` and `Review`. From CO-137, `Apply` and `ErrStale`. `results.Range.Words` and `results.Verdict` (CO-132); `campaign.Service.Get` for names; `design/out/suggestions.html` (CO-131).
- **Produces:** the routes `GET /suggestions`, `POST /suggestions/{id}/apply` and `POST /suggestions/{id}/dismiss`; the navigation entry "Suggestions".

## Constraints
- Every POST passes `web.Gate` (same origin); a GET never changes anything.
- A brief, an angle's name and a reason come from a model or the owner: escaped, never `template.HTML`.
- Handlers stay thin; no SQL in the handler.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSuggestionShowsItsEvidence`
- [ ] `TestApplyFromTheScreen`
- [ ] `TestStaleSuggestionSaysWhy`
- [ ] `TestDismissFromTheScreen`
- [ ] `TestModelTextIsEscaped`
- [ ] `TestApplyRefusesAnotherOrigin`
- [ ] `TestBeforeTheFirstReviewSaysWhen`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §7 and §16 · architecture-fleet §17.5 and §17.6
