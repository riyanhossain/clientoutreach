---
id: CO-082
title: Owner guide and lead-sources runbook
milestone: R4
wave: 28
priority: P1
size: M
area: docs
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-080, CO-084]
owns: [docs/guide/strategy.md, docs/runbooks/lead-sources.md]
---

## Context
The owner may never have written a brief or a strategy, and may not know what each lead source reads. The guide walks them through the screens CO-080 and CO-084 built. The runbook says what each lead source asks for and never reads. R4 has no web search (CO-069; CO-078 dropped). Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`docs/guide/strategy.md` (new), `docs/runbooks/lead-sources.md` (new).

## Change
1. **`docs/guide/strategy.md`:**
   - write the brief;
   - ask for a proposal and read what the bot didn't have;
   - edit a section, or paste a strategy in plain words;
   - approve, and what approving starts;
   - read a lead's evidence and follow its links;
   - what a new version changes for sequences already approved.
2. **`docs/runbooks/lead-sources.md`:**
   - each source: what it asks, what it reads, and what it never reads or fetches:
     - OpenStreetMap map data;
     - Overture Maps places: about 15 MB downloaded per area, no account, the newest monthly release, and its licence;
     - page reading: listing pages the strategy names, and a lead's own site;
   - robots.txt, and the shared platforms and directories that are never fetched;
   - contact addresses come only from a lead's own site, never from a map or a listing;
   - why there is no web search: every useful engine forbids automated use or needs a paid key (CO-069), and a keyed search is the owner's later choice.

## Interfaces
- **Consumes:** the screens of CO-080, CO-081 and CO-084, the sources of CO-079 and CO-083, CO-069's report.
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
- [ ] The runbook says what each source (OpenStreetMap, Overture, page reading) asks for and never reads, and why there is no web search.
- [ ] Plain words throughout.
- [ ] `make verify` is green.

## References
PRD-v2 §7, §8, §12.1 and §17 · architecture-fleet §14 · CO-069
