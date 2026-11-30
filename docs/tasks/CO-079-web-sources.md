---
id: CO-079
title: Page reading as a lead source
milestone: R4
wave: 26
priority: P0
size: L
area: sources
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-069, CO-070, CO-071, CO-073, CO-075]
owns: [internal/sources/web/**, internal/campaign/jobs*.go, internal/sources/osm/job*.go]
---

## Context
Map data is the only lead source today (`sources/osm`). `campaign.HandleSource` fans out only to `source.osm.fetch` (`campaign/jobs.go:39-61`), and every lead found goes to the site check. This task adds web search (through the fleet: CO-071, CO-078) and page reading (CO-073) as lead sources, and sends found leads to evidence gathering (CO-075) when their campaign asks for quotes.

**Decided after CO-069 (2026-12-01):**
- **No web search in R4.** No permitted engine was free and useful, so this task builds page reading and the routing only. It writes no search code: no `Searcher`, no `HandleSearch`, no `source.web.search` job. CO-078 is dropped.
- **No Crawl4AI** (owner): pages are read in Go through the safe client (`sitecheck.Read`).
- **Starter blocklist:** CO-069's report §1.2 lists the platforms and directories never to fetch.

Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/sources/web/` (new), `internal/campaign/jobs.go`, `internal/sources/osm/job.go`, and their tests.

## Change
1. **`campaign.HandleSource`** reads each active `osm` or `web` campaign's `SourceConfig` (replacing the private type in `jobs.go`) and queues:
   - one `source.osm.fetch` per area, as now, plus `evidence` and `fit`;
   - one `source.web.read {campaign_id, url, as: listing, fit}` per page.

   Each has a dedupe key per campaign and item. This handler is the only code that queues a listing read, and only for the campaign's own pages.
2. **`osm.HandleFetch`:** with evidence `quotes`, each lead still at `found` goes to `lead.evidence {lead_id, fit}` (dedupe key `evidence:<lead_id>`) instead of `sitecheck.run`. Without it, nothing changes.
3. **A campaign's `Phrases` queue nothing:** there is no web search in R4.
4. **`sources/web.HandleRead`** never fetches a shared platform or directory: a fixed host list in the package covering social networks, review sites, maps, marketplaces and business directories, starting from CO-069's report.
   - **`as: listing`:** prompt `source.page` v1 (task `extract`) names the businesses on the page and each one's own site. That site must be one of `Page.Links` and not on the list, and it becomes a `source.web.read` with `as: site`. Addresses on a listing page are dropped.
   - **`as: site`:** `source.page` v1 says whether the page is one business's own site, and gives its name, city, and postal address text with its country code.
     - The address counts only if it appears word for word on the page, and the country comes only from it. Otherwise the country stays empty, and the lead is never enrolled.
     - The lead is upserted: kind `business`, segment `A`, source `web`, source ref its domain, website its origin. The page's `Emails` become published identities.
     - Then `lead.evidence {lead_id, fit}` is queued. Leads found on the web always gather quotes.
   - Either way it records `source.page_read` with counts.
5. **`wire.go`**, a shared registry: construct `sources/web` and register `HandleRead`. `strategy` stays without `WithWebSearch`.

## Interfaces
- **Consumes:** `campaign.SourceConfig`, `EvidenceQuotes`; `sitecheck.Read`, `Page`; the `lead.evidence` job kind; `leads.Service`; `llm.Client`.
- **Produces:** `sources/web.New`, `(*Source).HandleRead`, the job kind `source.web.read`, the `source.osm.fetch` fields `evidence` and `fit`, and prompt `source.page` v1.

## Constraints
- **Usage policy:** robots.txt on every read (`sitecheck.Read`); a page is read as a listing only if the approved strategy names it; shared platforms and directories are never fetched.
- Contact addresses come only from a lead's own site.
- Page text goes to the model for one call and is never stored or logged.
- Version 1 behaves as today: an osm campaign without `evidence` still goes to the site check.
- Never contact a real person or a live account; tests use in-process fakes (`httptest` sites, `llmtest.NewFake`).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestListingReadOnlyFromApprovedPages`
- [ ] `TestPlatformsAndDirectoriesNeverFetched`
- [ ] `TestCountryOnlyFromThePage`
- [ ] `TestQuotesCampaignRoutesToEvidence`
- [ ] `TestPhrasesQueueNoSearch`
- [ ] `make verify` is green.

## References
PRD-v2 §8 and §12 · architecture-fleet §14 · CO-014, CO-069
