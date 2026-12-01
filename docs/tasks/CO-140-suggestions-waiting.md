---
id: CO-140
title: Suggestions waiting, on Overview and the fleet screen
milestone: R7
wave: 44
priority: P1
size: S
area: fleet
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-130, CO-134]
owns: [internal/summary/**, internal/fleet/web/needs*.go, internal/web/overview*.go, internal/web/templates/overview/**]
---

## Context
A weekly suggestion helps only if the owner sees it. The bot's Overview and the fleet's "Needs you" list each gain a line for open suggestions (PRD-v2 §13.1 and §13.2). The fleet still gets a count only. Names and rules: architecture-fleet §17.

## Change
1. **`summary`** fills `Summary.NeedsYou.Suggestions` with the count of open suggestions, in SQL, as it counts approval items.
2. **The fleet's "Needs you"** shows "2 suggestions" for that bot, last (least urgent), linking to that bot's Suggestions screen as the other items link to theirs.
3. **Overview's "Needs you"** shows the same line from `Deps.Improve.CountOpen`, linking to `/suggestions`.

## Interfaces
- **Consumes:** `fleetclient.Summary.NeedsYou.Suggestions` and the `suggestions` table (CO-130); `web.Deps.Improve`, `improve.Service.CountOpen` (CO-134); the fleet's existing "Needs you" list.
- **Produces:** nothing new.

## Constraints
- Counts only: no suggestion text leaves the bot (architecture-fleet §7).
- A stopped bot shows dashes, never an old count, as for every other figure.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSummaryCountsOpenSuggestions`
- [ ] `TestFleetNeedsYouListsSuggestionsLast`
- [ ] `TestOverviewShowsSuggestionsWaiting`
- [ ] `make verify` is green.

## References
PRD-v2 §13 · architecture-fleet §7 and §17.5
