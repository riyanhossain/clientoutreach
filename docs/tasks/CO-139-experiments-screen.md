---
id: CO-139
title: The Experiments screen
milestone: R7
wave: 44
priority: P1
size: S
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-131, CO-132, CO-133]
owns: [internal/web/experiments*.go, internal/web/templates/experiments/**]
---

## Context
"Which wording works?" (PRD §7.2). The owner sees each experiment's angles side by side, how sure the comparison is, and how long until it can say. Names and rules: architecture-fleet §17.

## Change
1. **`GET /experiments`**, as in `design/out/experiments.html`:
   - running experiments, each with its campaign and each angle's enrolled and counted, plus positive replies, replies and stops per 100;
   - the verdict's words, and while too early, `DaysToGo` in plain words ("about 3 more weeks at this pace", or "no new leads in the last two weeks");
   - ended experiments with their dates and final verdict;
   - with none, how to start one ("Give a campaign a second angle").
2. The route in `routes.go` and "Experiments" in `nav.go`.

## Interfaces
- **Consumes:** `web.Deps.Experiments`, `experiment.Service.List`, `Outcome`, `Experiment` (CO-133); `results.Range.Words`, `results.Verdict` (CO-132); `campaign.Service.Get` for names; `design/out/experiments.html` (CO-131).
- **Produces:** the route `GET /experiments`; the navigation entry "Experiments".

## Constraints
- Read-only screen: no POST. Handlers stay thin; no SQL in the handler.
- "Angle", never "variant", on screen.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestExperimentsShowEachVerdictInWords` (all four states)
- [ ] `TestTooEarlySaysWhatIsMissingAndHowLong`
- [ ] `TestEndedExperimentsAreListed`
- [ ] `TestNoExperimentsSaysHowToStartOne`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD §7.2 · architecture-fleet §17.2, §17.5 and §17.6
