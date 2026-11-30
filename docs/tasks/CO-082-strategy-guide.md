---
id: CO-082
title: Owner guide and lead-sources runbook
milestone: R4
wave: 27
priority: P1
size: M
area: docs
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-078, CO-080]
owns: [docs/guide/strategy.md, docs/runbooks/lead-sources.md, docs/runbooks/fleet-install.md]
---

## Context
The owner may never have written a brief or a strategy, and may not know what the search service reads. The guide walks them through the screens CO-080 built. The runbook says what each lead source asks for and never reads, and what to do when search isn't set up (CO-078). Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`docs/guide/strategy.md` (new), `docs/runbooks/lead-sources.md` (new), `docs/runbooks/fleet-install.md`.

## Change
1. **`docs/guide/strategy.md`:**
   - write the brief;
   - ask for a proposal and read what the bot didn't have;
   - edit a section, or paste a strategy in plain words;
   - approve, and what approving starts;
   - read a lead's evidence and follow its links;
   - what a new version changes for sequences already approved.
2. **`docs/runbooks/lead-sources.md`:**
   - each source (map data, web search, page reading): what it asks, what it reads, and what it never reads or fetches;
   - robots.txt, the shared platforms and directories that are never fetched, and the allowlisted engines with the fleet's pace;
   - "search not set up": what the owner sees, and re-running the install line.
3. **`docs/runbooks/fleet-install.md`:** the new search service, its memory, and that it is optional and pulled from its own publisher.

## Interfaces
- **Consumes:** the screens of CO-080 and CO-081, the search service of CO-078, CO-069's report.
- **Produces:** the owner's guide to strategy and the lead-sources runbook.

## Constraints
- Plain words for someone who isn't an engineer: no container names, variable names or file paths in the guide. The runbook names a command only where the owner types one.
- Screens are described by the words on them, as built.
- No real names, addresses or businesses: `example.com` and invented examples only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The guide covers brief → propose → edit or paste → approve → reading the evidence.
- [ ] The runbook says what search asks and never reads, and what to do when search isn't set up.
- [ ] Plain words throughout.
- [ ] `make verify` is green.

## References
PRD-v2 §7, §8, §12.1 and §17 · architecture-fleet §14 · CO-069
