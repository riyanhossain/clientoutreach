---
id: CO-014
title: Map-data lead source
milestone: R1
wave: 4
priority: P0
size: M
area: sources
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-005, CO-011]
owns: [internal/sources/osm/**]
---

## Context
Segment A leads come from open map data: businesses in a chosen area and category that list a website ([PRD §6.1](../PRD.md#61-lead-hunting)). OpenStreetMap data is free to use, which keeps the bot at zero cost. Read [architecture §5](../architecture.md#5-jobs-and-schedules) (`source.osm.fetch`) and [§4](../architecture.md#4-database) (`campaigns.source_config_json`).

## Target
`internal/sources/osm/overpass.go`, `internal/sources/osm/area.go`, `internal/sources/osm/job.go`.

## Change
1. **Read the current usage policies first** for the Overpass API and for Nominatim (endpoints, rate limits, required headers, caching). Follow them and name what you read, and the date, in the PR. If a policy requires a contact address in requests, `ask` the coordinator; do not put anyone's email in code.
2. **`ResolveArea(ctx, name, country string) (Area, error)`.** Looks the place name up through Nominatim, restricted to the country, and returns `Area{Country, Name string; OSMAreaID int64}`. No match returns `ErrAreaNotFound`. One request per call; callers store the result in the campaign so it is resolved once.
3. **`Fetch(ctx, q Query) ([]leads.NewLead, error)`** with `Query{Area Area; Categories []string; Limit int}`. Categories are OSM `key=value` pairs such as `amenity=dentist` or `shop=bakery`; reject anything else. Builds one Overpass query for nodes, ways and relations in the area that match any category **and** carry a `website` or `contact:website` tag, with a server-side timeout and a result limit (default and maximum 500).
4. **Mapping.** For each element with a name and a website: `Kind` `business`, `Segment` `A`, `Source` `osm`, `SourceRef` `osm:<type>/<id>`, `Name`, `Website`, `City` from `addr:city`, `Country` from the query. An `email` or `contact:email` tag becomes a published email identity. Elements without a name or website are skipped.
5. **Job `source.osm.fetch`** `{campaign_id, country, area, categories}` where `area` is the stored area object: fetch, `Upsert` every lead, and for each upserted lead still at stage `found` enqueue `sitecheck.run` with dedupe key `sitecheck:<lead_id>`. Including existing `found` leads repairs a check lost to a crash between `Upsert` and the enqueue (PM decision, 2026-11-16). HTTP 429 or 504 from Overpass returns an ordinary error so the queue retries with backoff.
6. Base URLs are options (`WithOverpassURL`, `WithNominatimURL`) so tests use `httptest`. Register the handler in `wire.go`.

## Interfaces
- **Consumes:** `leads.Service.Upsert`, `jobs.Queue`, `sitecheck`'s job kind name (`sitecheck.run`, by string).
- **Produces:** `osm.New`, `(*Source).ResolveArea`, `(*Source).Fetch`, `osm.Area`, `osm.Query`, `osm.ErrAreaNotFound`, the `source.osm.fetch` handler.

## Constraints
- One request at a time to each service; never in a loop without the policy's delay.
- No scraping of map websites; only the documented APIs.
- The request `User-Agent` names the program generically, with no personal details.

## Ownership
May edit `internal/sources/osm/**` and the shared registry files.

## Acceptance
- [ ] `TestFetchBuildsQueryForAreaAndCategories`: the fake server receives a query containing the area id, each category and the website filter.
- [ ] `TestFetchMapsElementsToLeads`: nodes and ways with `website`, `contact:website`, `addr:city`, `email`.
- [ ] `TestFetchSkipsElementsWithoutNameOrWebsite`.
- [ ] `TestFetchRejectsMalformedCategory` (`dentist`, `amenity=`, `a=b;drop`).
- [ ] `TestFetchCapsLimitAtFiveHundred`.
- [ ] `TestResolveAreaReturnsIDAndNotFound`.
- [ ] `TestJobUpsertsAndEnqueuesSiteCheckForNewLeadsOnly`: running the job twice enqueues each site check once.
- [ ] `TestJobEnqueuesSiteCheckForExistingLeadStillFound` and `TestJobSkipsSiteCheckForScoredLead`.
- [ ] `TestJobReturnsErrorOnRateLimit`.

## References
[PRD §6.1](../PRD.md#61-lead-hunting) · Overpass API and Nominatim usage policies
