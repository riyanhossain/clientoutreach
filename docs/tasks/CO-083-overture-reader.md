---
id: CO-083
title: Overture Maps places as a lead source
milestone: R4
wave: 26
priority: P0
size: L
area: sources
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-069, CO-070]
owns: [internal/sources/overture/**, go.mod, go.sum]
---

## Context
CO-069's report (`docs/research/r4-lead-supply.md`) found that Overture Maps places is the only free source that allows automated use and has real volume. It had 140 times more agencies with their own website than OpenStreetMap, and 29 times more Texas trades businesses. The owner approved building it in R4 (2026-12-01).

This task builds the reader and its fetch job as one self-contained package. CO-084 wires it into the strategist, campaigns and screens.

Facts checked against Overture's documentation on 2026-12-01; recheck them before coding:
- **Catalog.** The official STAC catalog is `https://stac.overturemaps.org/catalog.json`. Its field `latest` names the newest release. From there, `/<release>/places/place/collection.json` links one item per Parquet file, and each item gives `assets.aws.href` (the file's HTTPS URL) and `bbox` as `[xmin, ymin, xmax, ymax]`.
- **Retention.** Releases come monthly and are kept 60 days, so a pinned release name stops working. Always read `latest`.
- **Files.** About 16 ZSTD-compressed GeoParquet files of about 750 MB each. Rows are clustered in space, each file has 256 to 512 row groups, and the footer is about 3 MB.
- **Columns.** `bbox` is a struct of four doubles in the order `xmin, xmax, ymin, ymax`. One metro costs about 15 MB and about 375 range requests.
- **No account, no key.** Anonymous `GET` with a `Range` header works on the S3 HTTPS endpoint.
- **Schema v2.0.0.** The columns read are `id`, `names.primary`, `basic_category`, `websites` (list of string), `addresses` (list of struct `locality`, `region`, `postcode`, `country`, `freeform`), `operating_status` (`open`, `temporarily_closed`, `permanently_closed`) and `confidence`. The old `categories` column was removed on 2026-09-23. The 2026-12-16 release is reserved for breaking changes.
- **Licence.** CDLA-Permissive-2.0, Apache-2.0 and CC0. Using the data internally places no obligation.

Names and rules: architecture-fleet §14.

## Target
`internal/sources/overture/` (new), and `go.mod`/`go.sum` for one new dependency.

## Change
1. **Dependency:** `github.com/parquet-go/parquet-go` (Apache-2.0, pure Go, builds with `CGO_ENABLED=0`). Add it with `go get`, and justify it in the PR. Open files with `parquet.ReadBufferSize(4 << 20)`: the 4 KB default makes no progress over a network.
2. **`NewReader(hc, catalogURL)` and `(*Reader).Places(ctx, bbox, categories)`:**
   - Read the catalog's `latest`, then that release's place items. Keep only the items whose `bbox` overlaps the area.
   - Open each such file through an `io.ReaderAt` that makes one HTTP range `GET` per `ReadAt`.
   - Read only the row groups whose `bbox` column statistics overlap the area, and only the columns above.
   - Keep a place only when all of these hold:
     - its bbox is inside the area;
     - its `basic_category` is one of `categories`;
     - `operating_status` is `open` or empty;
     - it has at least one website with an `http` or `https` address.
   - Return the places highest `confidence` first.
   - **`ErrSchemaChanged`** when the newest release lacks a column read here, or has a different type for one. Return it, never guess.
   - **Hosts.** A file URL is followed only when it uses `https` on `overturemaps-us-west-2.s3.us-west-2.amazonaws.com`, or the catalog's own scheme and host (which is how tests serve it). Any other URL is an error, and nothing is fetched.
3. **`Categories()` and `IsCategory(s)`:** Overture's `basic_category` labels (about 280), embedded as a text file in the package, copied from Overture's documentation and with the source URL and date at its top.
4. **`New(rd, ld, q, c)` and `(*Source).HandleFetch`** for `source.overture.fetch {campaign_id, bbox, categories, evidence, fit}`. `bbox` is `[4]float64`: west, south, east, north. CO-084 fills it from the area.
   - Each place becomes `leads.NewLead`:
     - kind `business`, segment `A`, source `overture`, source ref the place's `id`;
     - name `names.primary`, city `locality`, and country the first address's `country`, upper-cased;
     - website the origin of its first website.
   - Never an identity: contact addresses come only from the lead's own site (architecture §9).
   - **Routing.** With evidence `quotes`, a new lead or one still at `found` goes to `lead.evidence {lead_id, fit}`, dedupe key `evidence:<lead_id>`. Otherwise it goes to `sitecheck.run`, exactly as `osm.HandleFetch` does.
   - **At most 200 new leads per fetch,** highest confidence first. `shortcut: a fixed cap per area per run; make it follow the campaign's daily volume if owners need more.`
   - `ErrSchemaChanged` is a `jobs.Permanent` error. Network errors are returned, so the job retries.

## Interfaces
- **Consumes:** `leads.Service` (`Upsert`), `jobs.Queue`, the `lead.evidence` and `sitecheck.run` job kinds, `campaign.EvidenceQuotes`, `clock.Clock`.
- **Produces:** `overture.NewReader`, `(*Reader).Places`, `Place`, `ErrSchemaChanged`, `Categories`, `IsCategory`, `CatalogURL`, `New`, `(*Source).HandleFetch`, and the job kind `source.overture.fetch` (architecture-fleet §14.2 and §14.3).

## Constraints
- Pure Go: no cgo, and no DuckDB or Arrow.
- No account, key or paid service. Read only the catalog and the files it names.
- Tests make no real network call. They use an `httptest` server serving a small STAC catalog and Parquet files the test writes with parquet-go, with several row groups far apart, so the test can prove that a far row group is never fetched.
- Never contact a real person or a live account; tests use in-process fakes.
- Don't register the handler in `wire.go`; CO-084 does that.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPlacesReadsOnlyOverlappingRowGroups`
- [ ] `TestPlacesKeepsOpenPlacesWithWebsitesInCategories`
- [ ] `TestPlacesUsesTheLatestRelease`
- [ ] `TestSchemaChangeIsAnError`
- [ ] `TestFileOnAnotherHostIsRefused`
- [ ] `TestFetchUpsertsLeadsWithoutIdentities`
- [ ] `TestFetchRoutesQuotesCampaignsToEvidence`
- [ ] `TestFetchCapsNewLeads`
- [ ] `TestCategoriesAreEmbedded`
- [ ] `make verify` is green.

## References
PRD-v2 §8 · architecture §9 · architecture-fleet §14 · CO-014, CO-069, `docs/research/r4-lead-supply.md`
