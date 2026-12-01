---
id: CO-131
title: Designs for comparison, experiments, quality and suggestions
milestone: R7
wave: 42
priority: P1
size: M
area: design
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-129]
owns: [design/build.mjs, design/styles.css, design/README.md, design/out/campaigns.html, design/out/experiments.html, design/out/quality.html, design/out/suggestions.html]
---

## Context
R7 adds four screens the approved design doesn't have: campaigns compared side by side, experiments, draft quality, and the weekly suggestions. Screens are built from the files in design/out, so they come first. The owner may not be technical, so every number keeps its count beside it and every uncertain one says so in plain words. Names and rules: architecture-fleet §17.

## Change
1. **`campaigns.html`** (`GET /campaigns`): every campaign in one table. Show channel, status, enrolled, contacted and counted. Show replies, positive replies and stop requests per 100, each with its likely range, then model cost and cost per positive reply. Add the window (30 days, 90 days, all), and a line on what "counted" means and how many are still waiting for replies. No campaign is called the winner (§17.2).
2. **`experiments.html`** (`GET /experiments`): running experiments, each angle's numbers, and the verdict in words in each of its four states: too early (with what's missing and the days to go), no clear difference, mixed, clear. Then ended experiments, and the empty state.
3. **`quality.html`** (`GET /quality`): unchanged, edited and rejected per kind of item and prompt version, with trusted sends counted apart. Add the commonest rejection reasons, edits per step, fact checks passed, and drafts stopped for missing facts.
4. **`suggestions.html`** (`GET /suggestions`): the latest weekly review: each campaign's week and trend, experiments, quality and notes. Then open suggestions of the three kinds, each with its evidence, Apply (with a line saying the campaign goes back to review all) and Dismiss. Add a stale suggestion's message, past decisions, and the state before the first review.
5. Keep the existing tokens, components and sidebar, adding "Suggestions", "Experiments" and "Quality", in light and dark. Follow the README's rule: a percentage only from a denominator of 20.

## Interfaces
- **Consumes:** the states, words and routes in architecture-fleet §17.2, §17.5 and §17.6; the tokens and components in `design/styles.css`.
- **Produces:** the four design files and their rows in `design/README.md`.

## Constraints
- Design only: no Go code.
- Plain words for someone who isn't an engineer: "angle", not "variant"; no table, job or file names on screen.
- Invented sample data and `.example` addresses only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The four files render in light and dark; screenshots in the PR
- [ ] Every verdict state and every suggestion status in architecture-fleet §17 has a place on screen
- [ ] Every rate shows its count and range, or "too few to say" below 20
- [ ] `make verify` is green.

## References
PRD §7.2 and §7.4 · PRD-v2 §7 and §13.3 · architecture-fleet §17
