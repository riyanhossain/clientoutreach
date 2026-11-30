---
id: CO-069
title: Measure lead supply for the owner's first non-website brief
milestone: R4
wave: 24
priority: P0
size: M
area: research
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-064]
owns: [docs/research/**]
---

## Context
Version 1 finds businesses in map data and checks their websites, which only suits a bot selling website work. For other niches, nobody knows how many good leads the permitted sources can give, so R4 measures that first, before anything is built on it (PRD-v2 §8). CO-078 (the search service) and CO-079 (web sources) wait for this report.

**This task can't start without two things from the owner, and the PM confirms both before dispatch:**
1. **The owner's first non-website brief** (PRD-v2 §8 and §18): what is offered, to whom, where, what proof exists, and what must never be said.
2. **The owner's OK for this task's live read-only requests.** They read public search results and public pages only. They contact no one, sign in to nothing and post nothing.

**Owner decisions this report informs:**
- **Crawl4AI.** PRD-v2 §8, §12 and §15 adopt it for page reading. This plan reads pages in Go through sitecheck's safe client instead (CO-073), because Crawl4AI fetches outside that client, adds a browser container, and the model already does the extraction. This reverses a recorded decision, so it's the owner's call. The count of pages that need JavaScript is the evidence for it.
- **If no permitted search engine is free and useful,** the owner chooses between dropping web search from R4 and accepting an account with a search provider. The default is to drop it; R4 then ships map data and page reading only.

Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`docs/research/r4-lead-supply.md`

## Change
1. **Terms before requests.** For each candidate source, read its current terms first and record the link, the date read, whether automated use is allowed, the licence of its data, and its stated rate limit. A source whose terms forbid automated access gets no requests. The candidates:
   - SearXNG and each engine it can query, one engine at a time (run locally from its official image, with settings as architecture-fleet §14.5);
   - reading a business's own pages and listing pages with a plain fetch, under sitecheck's rules (public addresses only, 2 MB, robots.txt);
   - OpenStreetMap through Overpass and Nominatim, as version 1 does;
   - the Overture Maps places dataset.
2. **Capped, read-only live requests.** At most 1 a second per host, robots.txt honoured, a generic user agent naming the program, no sign-in and no form posted. State each source's request budget in the report before spending it, with no more than 50 searches per engine and 300 pages in all.
3. **The funnel,** per source, for the brief's phrases and places: hits → distinct businesses → an own website → a published contact address on that site → in a country whose email rule isn't off. Also count the sites that show no useful text without JavaScript.
4. **Supply against capacity:** the qualified-looking leads a day each source could feed, against one bot's sending capacity (20 first contacts a day per mailbox after the ramp, and 300 a day at full pool volume, PRD-v2 §8).
5. **Recommendations:**
   - the engine allowlist and the fleet's search pace, for CO-078;
   - for each source, build it or not, for CO-079;
   - whether Crawl4AI is needed.

## Interfaces
- **Consumes:** PRD-v2 §8, §15, §17 and §18; architecture-fleet §14; `docs/compliance/email-rules.md` for which countries allow email.
- **Produces:** the allowlist and pace that CO-078 builds in, and the build-or-not answer per source that CO-079 follows.

## Constraints
- **No personal data** in the report or anywhere in git: counts, the names of search engines and data services, and `example.com` placeholders only. No business names, street addresses, people's names or email addresses.
- Documents only. Any scratch script stays outside the repository.
- Never contact a real person or a live account: read-only requests, no sign-in, nothing sent to any address found.
- No paid service, key or account. If the only useful engine needs one, say so and stop there; the owner decides.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The funnel table, per source, with the count at each step and the share of pages that need JavaScript.
- [ ] The terms table: source, link, date read, automated use allowed, licence, rate limit.
- [ ] The engine allowlist and the search pace, each with its reason.
- [ ] Supply against capacity per source, with the recommendation to build each source or not, and on Crawl4AI.
- [ ] No personal data anywhere in the diff.
- [ ] `make verify` is green.

## References
PRD-v2 §8, §15, §17 and §18 · architecture-fleet §14
