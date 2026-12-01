---
id: CO-136
title: The Quality screen
milestone: R7
wave: 43
priority: P1
size: S
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-131, CO-132]
owns: [internal/web/quality*.go, internal/web/templates/quality/**]
---

## Context
Draft quality answers "which prompts need work?" (PRD §7.2). The owner's edits and rejection reasons are the main quality signal (PRD §6.3), and they already sit in the action log and the messages. Names and rules: architecture-fleet §17.

## Change
1. **`GET /quality`**, as in `design/out/quality.html`, with `?days=30` (the default), `90` or `0` for all:
   - per item kind and prompt version, unchanged, edited and rejected, each with its range, and trusted sends counted apart (`Quality`);
   - the commonest rejection reasons (`Reasons`, every campaign, ten at most);
   - edits per step for each campaign (`StepEdits`);
   - fact checks passed and drafts stopped for missing facts (`Checks`).
2. The route in `routes.go` and "Quality" in `nav.go`.

## Interfaces
- **Consumes:** from CO-132, `web.Deps.Results`, `results.Service.Quality`, `Reasons`, `StepEdits`, `Checks` and `results.Range.Words`; `campaign.Service.List` for names; `design/out/quality.html` (CO-131).
- **Produces:** the route `GET /quality`; the navigation entry "Quality".

## Constraints
- A reason is the owner's own text: escaped, never `template.HTML`.
- Handlers stay thin; no SQL in the handler. Plain words: "Approved as written", "Edited, then approved", "Rejected".
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestQualityShowsSharesPerKindAndPrompt`
- [ ] `TestQualityKeepsTrustedApart`
- [ ] `TestQualityReasonsAreEscaped`
- [ ] `TestQualityWindowChoice`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD §6.3 and §7.2 · architecture-fleet §17.2 and §17.5
