# R4 Lead Supply Measurement

**Date:** 2026-12-01  
**Task:** CO-069 (feeds CO-078, CO-079, and owner decisions on web search and Crawl4AI)  
**Scope:** Sample briefs, measured side by side under live, capped, read-only requests.

> **Sample briefs.** The two briefs measured in this report are **sample briefs** approved by the owner for measurement before R4 build work begins, not live campaigns:
>
> - **Brief A (non-local B2B):** an invoicing tool for small marketing and design agencies (2 to 30 staff) in the United States and the United Kingdom. Proof: none claimed. Never say: nothing beyond the offer.
> - **Brief B (local trades):** bookkeeping clean-up for small trades businesses (plumbers and electricians, 1 to 20 staff, no in-house bookkeeper) in Texas, United States. Proof: none claimed. Never say: nothing beyond the offer.
>
> No real person was contacted, nothing was sent, no form was posted, and no account or API key was created. This report contains aggregate counts, search-engine and data-service names, and `example.com` placeholders only.

---

## Executive summary

1. **Web search via SearXNG produces zero usable leads under free, terms-permitted access.** Every mainstream web engine SearXNG can query forbids automated scraping in its terms and/or `robots.txt` (0 requests sent). Commercial search APIs require an account, key, or payment (or, for Marginalia's free tier, forbid commercial use under CC-BY-NC-SA 4.0). The four free, unauthenticated, terms-permitted engines (`wikipedia`, `wikidata`, `yacy`, `wiby`) returned **0 qualified leads across 120 live queries**.
   - **Recommendation for CO-078:** **Drop web search from R4 by default** (empty allowlist `[]`; close CO-078 unbuilt) unless the owner opts into a keyed API such as Brave Search API (pace if later adopted: 1 search every 5 seconds fleet-wide).
2. **Overture Maps Places is the only free, zero-account, terms-permitted source that supplies scalable volume for both briefs.** It is permissively licensed (`CDLA-Permissive-2.0`, `Apache-2.0`, `CC0-1.0`, with **no OpenStreetMap data and no ODbL share-alike**), has no Overture rate limit, and delivered **140x more own-website agencies** in four US/UK metros (4,360 vs 31) and **29x more own-website Texas trades businesses** in four Texas metros than OpenStreetMap has in the entire state of Texas (3,215 vs 111).
   - **Recommendation for R4 / CO-079:** **Add Overture Maps Places as a lead source** (new task alongside CO-079), keep OpenStreetMap as-is, keep plain Go page reading (`sitecheck.Read`) for business sites and owner-supplied listing pages, and leave `HandleSearch` as the standalone no-op.
3. **Plain Go page reading (`sitecheck.Read`) works well enough to reject Crawl4AI.** Across **180 live business websites** tested from Overture and OpenStreetMap, **98 (54.4% of all sites; 77.8% of the 126 reachable HTML sites)** returned useful text without JavaScript. Only **28 (15.6% of all sites; 22.2% of reachable HTML sites)** showed no useful text without JavaScript. The remaining **54 (30.0%)** were unrecoverable without violating product rules (dead DNS, HTTP/connection errors, `robots.txt` disallows, or WAF/anti-bot challenges that the product must never evade).
   - **Recommendation on Crawl4AI:** **Do not adopt Crawl4AI.** Confirm the reversal of PRD-v2 §8, §12, and §15 and read pages in Go through `sitecheck.Read` (CO-073).

---

## 1. Terms before requests

Every candidate source's current terms, licence, and stated rate limit were read directly from primary sources on **2026-12-01** before sending requests. Sources whose terms forbid automated access, require an account/paid key, or forbid commercial use received **zero requests**.

### 1.1 Candidate sources and SearXNG engines

| Source | Primary terms / licence link | Date read | Automated use allowed? | Data / software licence | Stated rate limit | Requests sent? |
|---|---|---|---|---|---|---|
| **SearXNG** (self-hosted metasearch software) | [LICENSE](https://raw.githubusercontent.com/searxng/searxng/master/LICENSE), [Docs](https://docs.searxng.org/) | 2026-12-01 | Software only; upstream engine terms govern queries | AGPL-3.0-or-later (software) | Local instance; depends on upstream engines | Local container only (4 permitted engines below) |
| **Google Search** (`google`) | [Terms](https://policies.google.com/terms), [robots.txt](https://www.google.com/robots.txt) | 2026-12-01 | **No.** Forbids scraping content and requires obeying `robots.txt`, which sets `Disallow: /search` | Proprietary | N/A (forbidden) | **0** |
| **Google Custom Search JSON API** (`google cse`) | [Overview](https://developers.google.com/custom-search/v1/overview) | 2026-12-01 | Only with Google Cloud account & API key | Proprietary | 100 free queries/day; paid beyond | **0** (needs account/key) |
| **Bing** (`bing`) | [Microsoft Services Agreement](https://www.microsoft.com/en-us/servicesagreement), [robots.txt](https://www.bing.com/robots.txt) | 2026-12-01 | **No.** Forbids impermissible scraping and automating inauthentic activity | Proprietary | N/A (forbidden) | **0** |
| **DuckDuckGo** (`duckduckgo`, `duckduckgo web`) | [Terms](https://duckduckgo.com/terms), [Acceptable Use](https://duckduckgo.com/acceptable-use), [robots.txt](https://duckduckgo.com/robots.txt) | 2026-12-01 | **No.** Forbids unauthorized access, framing/display in another service, and `robots.txt` sets `Disallow: /lite` and `Disallow: /html` | Proprietary / syndicated | N/A (forbidden) | **0** |
| **Startpage** (`startpage`) | [Terms of Service](https://www.startpage.com/en/terms-of-service/), [Privacy Policy](https://www.startpage.com/en/privacy-policy/), [robots.txt](https://www.startpage.com/robots.txt) | 2026-12-01 | **No.** Terms forbid any robot, spider, or automated process to access, retrieve, or scrape; `robots.txt` disallows `/do/`, `/sp/`, `/cgi-bin/` | Proprietary / syndicated | Blocks automated IP traffic | **0** |
| **Brave Search (web UI)** (`brave`) | [Terms of Use](https://brave.com/terms-of-use/), [robots.txt](https://search.brave.com/robots.txt) | 2026-12-01 | **No.** Forbids bypassing access controls or disproportionate load; `robots.txt` sets `Disallow: /search` and `Disallow: /api` | Proprietary | N/A (forbidden) | **0** |
| **Brave Search API** (`braveapi`) | [API Terms](https://api-dashboard.search.brave.com/terms-of-service), [Plans](https://api-dashboard.search.brave.com/app/plans) | 2026-12-01 | **Yes, with account & API key** (commercial use allowed) | Proprietary (API terms) | 50 req/s; $5/1,000 requests ($5/mo credit ≈ 1,000 free/mo) | **0** (needs account/key) |
| **Mojeek** (`mojeek`) | [Terms of Use](https://www.mojeek.com/about/terms.html) | 2026-12-01 | **No** for web UI ("automated means" forbidden unless an authorised paid API user; scraping expressly prohibited) | Proprietary | Paid API tiers only | **0** |
| **Qwant** (`qwant`) | [Legal / Privacy Policy](https://help.qwant.com/hc/fr-fr/articles/51727570783761-Politique-de-confidentialit%C3%A9) | 2026-12-01 | **No.** Treats automated/robot traffic as resource abuse/fraud and blocks it; no free public API | Proprietary / syndicated | N/A (blocked) | **0** |
| **Yahoo** (`yahoo`) | [Terms of Service](https://legal.yahoo.com/us/en/yahoo/terms/otos/index.html) | 2026-12-01 | **No.** Expressly forbids robots, spiders, scrapers, or automated data gathering without prior permission | Proprietary | N/A (forbidden) | **0** |
| **Yandex** (`yandex`, `yandex api`) | [Search License](https://yandex.com/legal/termsofuse/en/), [User Agreement](https://yandex.com/legal/rules/en/) | 2026-12-01 | **No** for commercial use (web search limited exclusively to personal, non-commercial use; API requires account/key) | Proprietary | N/A (non-commercial / keyed API) | **0** |
| **Dogpile, Swisscows, Yep** | [Dogpile](https://www.dogpile.com/support/terms), [Swisscows](https://swisscows.com/en/terms), [Yep](https://yep.com/terms/) | 2026-12-01 | **No.** Bot-mitigation / WAF blocks on terms/search pages (HTTP 202/403); no free public search API | Proprietary | N/A (blocked) | **0** |
| **Marginalia Search** (`marginalia`) | [API docs & terms](https://about.marginalia-search.com/article/api/) | 2026-12-01 | **Non-commercial only** on free key; commercial use requires paid metered subscription | Free API: **CC-BY-NC-SA 4.0** (non-commercial); engine: AGPL | Shared global limit on `public` key (503 on limit); paid commercial key | **0** (NC licence on free tier) |
| **Wikipedia** (`wikipedia` via SearXNG) | [Wikimedia Terms](https://foundation.wikimedia.org/wiki/Policy:Terms_of_Use), [API:Etiquette](https://www.mediawiki.org/wiki/API:Etiquette) | 2026-12-01 | **Yes** (read-only API allowed with descriptive User-Agent and etiquette) | CC BY-SA 4.0 | Serial / low concurrency (≤3 concurrent); ~200 req/min unauthenticated with valid UA | **Yes** (40 searches) |
| **Wikidata** (`wikidata` via SearXNG) | [Wikimedia Terms](https://foundation.wikimedia.org/wiki/Policy:Terms_of_Use), [Wikidata Licensing](https://www.wikidata.org/wiki/Wikidata:Licensing) | 2026-12-01 | **Yes** (read-only API allowed with descriptive User-Agent and etiquette) | CC0 1.0 | Same Wikimedia API etiquette (~200 req/min with valid UA) | **Yes** (40 searches) |
| **YaCy** (`yacy` via SearXNG) | [GPL-2.0 License](https://raw.githubusercontent.com/yacy/yacy_search_server/master/gpl.txt) | 2026-12-01 | **Yes** (decentralized P2P software; public demo peer or self-hosted) | GPL-2.0-or-later (software) | None stated (public demo peer `yacy.searchlab.eu` timed out) | **Yes** (20 searches) |
| **Wiby** (`wiby` via SearXNG) | [About](https://wiby.me/about/), [robots.txt](https://wiby.me/robots.txt) | 2026-12-01 | **Yes** (public `/json/?q=` endpoint, link-back required; `robots.txt` allows `/json/`) | GPLv2 (software); hobbyist/non-commercial web index | None stated (measured at ≤1 req/s) | **Yes** (20 searches) |
| **Plain HTTP fetch — business websites & permitted listing pages** (`sitecheck.Read`) | Per-host `robots.txt` and site terms (see §1.2 for blocked commercial directories) | 2026-12-01 | **Yes, per host** when `robots.txt` allows `*` and no site terms forbid automated read | Per-site copyright; facts & published contact addresses read transiently, never republished | Respect `Crawl-delay` or ≤1 req/s per host; 2 MB body cap; public IPs only | **Yes** (253 pages across runs) |
| **OpenStreetMap — Overpass API** | [FOSSGIS Terms](https://www.fossgis.de/arbeitsgruppen/osm-server/nutzungsbedingungen/), [Overpass Commons](https://dev.overpass-api.de/overpass-doc/en/preface/commons.html), [OSM Copyright](https://www.openstreetmap.org/copyright) | 2026-12-01 | **Yes** (read-only within fair-use quotas; descriptive User-Agent; heavy/commercial users encouraged to self-host) | ODbL 1.0 (attribution required; internal lead store is not database redistribution) | Dynamic slot quota (~10,000 queries & 1 GB/day ad-hoc; ~100 queries & 10 MB/day regular automated jobs; sequential) | **Yes** (sequential, 3.5s gap) |
| **OpenStreetMap — Nominatim** | [Nominatim Usage Policy](https://operations.osmfoundation.org/policies/nominatim/), [OSM Copyright](https://www.openstreetmap.org/copyright) | 2026-12-01 | **Yes** (light area lookups only; descriptive User-Agent; results must be cached; no bulk geocoding) | ODbL 1.0 | **Absolute max 1 req/s**, single-threaded; cache results | **Yes** (5 area lookups, cached) |
| **Overture Maps — Places dataset** | [Places Guide](https://docs.overturemaps.org/guides/places/), [Attribution](https://docs.overturemaps.org/attribution/), [Getting Data](https://docs.overturemaps.org/getting-data/) | 2026-12-01 | **Yes** (direct cloud-native GeoParquet reads from public AWS S3 / Azure buckets; no key or account) | **CDLA-Permissive-2.0** (Meta, Microsoft, PinMeTo), **Apache-2.0** (Foursquare), **CC0-1.0** (AllThePlaces); **no OSM / no ODbL** | No Overture rate limit (standard public S3 object-storage limits; releases retained 60 days on S3) | **Yes** (S3 Parquet bbox reads) |
| **Crawl4AI** *(evaluated, not fetched)* | [LICENSE](https://raw.githubusercontent.com/unclecode/crawl4ai/main/LICENSE) | 2026-12-01 | Self-hosted Chromium crawler (bypasses `sitecheck.NewSafeClient` unless re-architected) | Apache-2.0 **with added prominent-attribution clause** | N/A (local container; 2–4 GB RAM + 1–2 GB `/dev/shm`) | **0** |

### 1.2 Commercial directories and platforms never fetched (starter blocklist for CO-079)

Commercial business directories, review portals, and social platforms forbid automated scraping in their terms and/or deploy bot challenges. Primary terms confirmed on 2026-12-01:
- **Yelp** ([Terms of Service](https://terms.yelp.com/tos/en_us/20240710_en_us/)): explicitly forbids using any robot, spider, scraper, or automated process to access, retrieve, copy, or index the service.
- **LinkedIn** ([User Agreement](https://www.linkedin.com/legal/user-agreement)): explicitly forbids software, scripts, robots, or crawlers to scrape or copy profiles or other data.
- **Clutch** (`https://clutch.co/terms`): returned HTTP 403 anti-bot block on direct fetch; treated as closed/forbidden.

`sources/web.HandleRead` (CO-079) must never fetch these hosts (or subdomains of them), and must drop them when filtering search hits or listing-page outbound links:
- **Social & video networks:** `facebook.com`, `instagram.com`, `linkedin.com`, `x.com`, `twitter.com`, `tiktok.com`, `youtube.com`, `youtu.be`, `pinterest.com`, `reddit.com`, `nextdoor.com`, `vimeo.com`, `threads.net`
- **Commercial directories, review sites & marketplaces:** `yelp.com`, `yellowpages.com`, `yp.com`, `superpages.com`, `manta.com`, `bbb.org`, `angi.com`, `angieslist.com`, `thumbtack.com`, `houzz.com`, `homeadvisor.com`, `clutch.co`, `goodfirms.co`, `sortlist.com`, `designrush.com`, `trustpilot.com`, `g2.com`, `capterra.com`, `bark.com`, `yell.com`, `checkatrade.com`, `foursquare.com`, `mapquest.com`, `chamberofcommerce.com`, `dnb.com`, `zoominfo.com`, `apollo.io`, `crunchbase.com`, `kompass.com`, `glassdoor.com`, `indeed.com`
- **Maps, search & app stores:** `google.com`, `maps.google.com`, `apple.com`, `bing.com`, `amazon.com`, `etsy.com`, `ebay.com`, `play.google.com`
- **Portfolio & link-aggregator hosts (not an own business domain):** `linktr.ee`, `behance.net`, `dribbble.com`, `medium.com`, `github.com`, `business.site`, `sites.google.com`, `wixsite.com`, `wordpress.com`, `blogspot.com`, `squarespace.com`, `godaddysites.com`, `weebly.com`, `wix.com`

---

## 2. Request budget and actual spend

All live requests ran read-only with `User-Agent: outreach-sitecheck/1.0` (pages) or `outreach-lead-finder/1.0` (Overpass), ≤1 req/s per host (3.5s gap on Overpass; 10.5s gap when a host's `robots.txt` set `Crawl-delay: 10`), `robots.txt` honoured for `*`, public IPs only on every redirect hop, 2 MB body cap, 15s timeout, no sign-in, and no forms posted. Budgets below are cumulative totals across both sample briefs.

| Budget category | Cap | Actual spent | Notes |
|---|---:|---:|---|
| SearXNG — `wikipedia` | 50 searches | **40** | 20 Brief A + 20 Brief B (10 initial + 10 isolated confirmation per brief) |
| SearXNG — `wikidata` | 50 searches | **40** | 20 Brief A + 20 Brief B (10 initial + 10 isolated confirmation per brief) |
| SearXNG — `yacy` | 50 searches | **20** | 10 Brief A + 10 Brief B |
| SearXNG — `wiby` | 50 searches | **20** | 10 Brief A + 10 Brief B |
| SearXNG — all other engines | 50 searches | **0** | Forbidden by terms / `robots.txt`, keyed/paid, or non-commercial-only |
| Plain-fetch pages — SearXNG (`wiby` Brief B hits) | — | **10** | 10 candidate sites from Wiby Brief B hits |
| Plain-fetch pages — Overture Brief A sites | — | **60** | 60 sampled sites (15 each across Austin, Portland, Bristol, Manchester) |
| Plain-fetch pages — Overture Brief B sites | — | **54** | 40 sampled sites (10 each across Austin, DFW, Houston, San Antonio; home + contact/about) |
| Plain-fetch pages — OSM Brief A sites | — | **55** | All 40 OSM Brief A own-website leads (50 pages in completed run + 5 aborted duplicate fetches counted honestly against cap) |
| Plain-fetch pages — OSM Brief B sites | — | **45** | 40 sampled of 121 Texas trades own-website leads |
| Plain-fetch pages — Listing pages (Brief A) | — | **19** | 16 (Wikipedia listing + 15 outbound links) + 3 (two UK agency association listing URLs + 1 linked site) |
| Plain-fetch pages — Listing pages (Brief B) | — | **10** | 2 (Texas electrical association home + directory subpage) + 8 linked sites |
| **Total plain-fetch pages (all sources, both briefs)** | **300 pages** | **253** | **47 pages under the 300-page cap** |

---

## 3. Measurement methodology and definitions

- **Geographical samples:**
  - **Brief A (non-local US & UK):** Measured across four comparable metros — **Austin (US)**, **Portland (US)**, **Bristol (GB)**, and **Manchester (GB)** — for both OSM and Overture, plus 10 US/UK agency search phrases per SearXNG engine.
  - **Brief B (local Texas):** Measured across the **state of Texas** for OSM (`craft=plumber`, `craft=electrician`), across the **four largest Texas metros** (Austin, Dallas–Fort Worth, Houston, San Antonio; ~68% of Texas population) for Overture (`plumbing`, `electrician`), and across 10 Texas plumber/electrician search phrases per SearXNG engine.
- **Country email rules (`docs/compliance/email-rules.md`):**
  - **United States (`US`):** Seeded mode **`on`** — any published business email on the lead's own site passes.
  - **United Kingdom (`GB`):** Seeded mode **`off`** (legal reading `companies_only`, optional owner switch in Settings → Countries). Under `companies_only`, a lead passes **only** if its business name ends in `Ltd`, `Limited`, `PLC`, or `LLP` **and** the email is a role address (`info@example.com`, `hello@example.com`, …) at the business's own domain. Brief A tables report **seeded defaults (`US = on`, `GB = off`)** first, with the optional `GB = companies_only` estimate shown alongside.
- **No useful text without JavaScript (`needs_js`):** Classified as `< 50` visible words after stripping `<script>`, `<style>`, `<noscript>`, and `<template>` (matching `sitecheck.Read`), or `< 80` visible words accompanied by an explicit SPA mount marker (`#root`, `#app`, `#__next`, `#__nuxt`, `data-reactroot`) or a `<noscript>` prompt requiring JavaScript. WAF/bot challenges (HTTP 403/429/503 or challenge text such as Cloudflare verification) are counted separately because headless browsers must not evade anti-bot challenges (PRD-v2 §3).
- **Published contact address:** Extracted using `sitecheck`'s exact rules (`mailto:` links and visible-text addresses at the site's own domain or a free-mail provider, dropping placeholders and image filenames), reading the homepage plus at most one same-origin `contact` or `about` subpage when the homepage had no published address or country cue. Overture's and OSM's own `email` metadata tags are **not** counted as published contact addresses without verification on the business's own site (PRD-v2 §8).

---

## 4. Funnel tables

### 4.1 Brief A — Invoicing tool for small marketing & design agencies (US & UK)

| Source | Scope measured | Hits | Distinct businesses | Own website | Sites fetched (pages) | Published email on site | Country rule not `off` (seeded: US=`on`, GB=`off`) | Needs JS (of sites tested / of reachable HTML) |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| **SearXNG — `wikipedia`** | 20 queries (US/UK phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `wikidata`** | 20 queries (US/UK phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `yacy`** | 10 queries (US/UK phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `wiby`** | 10 queries (US/UK phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — mainstream & paid engines** | 12 engines | — | — | — | 0 (0) | 0 | 0 | Not queried (terms / account) |
| **Listing pages (plain fetch)** | 3 permitted listing URLs (Wikipedia list + 2 UK agency association pages) | 72 links (18 ext.) | 1¹ | 1 | 16 (19)² | 0 | 0 | 3 / 16 (18.8% all; 3 / 10 = 30.0% HTML) |
| **OpenStreetMap (Overpass)** | 4 metros (`office=advertising_agency\|graphic_design\|marketing\|design\|web_design`)³ | 47 | 47 | 31 (26 US, 5 GB); 40 pulled³ | 40 (50) | **14** (35.0%: 12 US, 2 GB) | **12** (30.0% US; 0 GB; 0 even if GB=`companies_only`) | **6 / 40 (15.0% all; 6 / 31 = 19.4% HTML)** |
| **Overture Maps Places** (release `2026-11-18.0`) | 4 metros (9 agency/design categories) | 6,092 | 5,823 open | **4,360** (2,080 US, 2,280 GB; 236 GB w/ UK legal form) | 60 (60) *(30 US, 30 GB)* | **16 / 60** (26.7%: 6/30 US = 20.0%, 10/30 GB = 33.3%) → **~1,176** projected in 4 metros | **6 / 60** sampled (6/30 US = 20.0%, 0 GB) → **~416** projected in 2 US metros *(+~47 in 2 GB metros if GB=`companies_only`)* | **12 / 60 (20.0% all; 12 / 39 = 30.8% HTML)** |

**Notes on Brief A:**
1. The Wikipedia list page linked almost exclusively to internal Wikipedia articles (55) and academic/library reference URLs (17 external links; 15 fetched, 0 agency sites). One UK agency association directory returned HTTP 200 with 258 words and only 1 external business link (its member list uses internal profile pages/JS pagination); the second returned HTTP 404. A US agency association directory checked during terms review served a JavaScript bot challenge even on `/robots.txt` and received 0 page requests.
2. Includes 15 outbound links from Wikipedia + 1 outbound link from the UK association page (plus the 3 listing pages themselves = 19 pages total).
3. The exact 4-metro Overpass count returned 47 hits → 47 named → 31 own domains (26 US, 5 GB). Page fetching ran across the 40-lead OSM Brief A pull saved from the earlier pass (all 31 four-metro domains plus 9 additional US/GB domains = 33 US, 7 GB). Of the 40 sites fetched: 25 useful text without JS, 6 needs JS, 2 WAF/challenge, 0 `robots.txt` disallowed, 2 dead DNS, 5 HTTP/fetch errors.
4. Of the 60 Overture Brief A sites fetched: 27 useful text without JS, 12 needs JS, 2 WAF/challenge, 1 `robots.txt` disallowed, **14 dead DNS (NXDOMAIN)**, and 4 HTTP/fetch errors. DNS verification confirmed all 14 unresolvable hosts were expired/dead domains (0 resolved to private IPs).

---

### 4.2 Brief B — Bookkeeping clean-up for small plumbers & electricians (Texas, US)

| Source | Scope measured | Hits | Distinct businesses | Own website | Sites fetched (pages) | Published email on site | Country rule not `off` (US = `on`) | Needs JS (of sites tested / of reachable HTML) |
|---|---|---:|---:|---:|---:|---:|---:|---:|
| **SearXNG — `wikipedia`** | 20 queries (TX trade phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `wikidata`** | 20 queries (TX trade phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `yacy`** | 10 queries (TX trade phrases) | 0 | 0 | 0 | 0 (0) | 0 | 0 | N/A |
| **SearXNG — `wiby`** | 10 queries (TX trade phrases) | 28 | 25 domains (**0 TX trades**) | 0 relevant | 10 (10) | 1 (off-topic) | **0** relevant | 2 / 10 (20.0% all; 2 / 8 = 25.0% HTML) |
| **SearXNG — mainstream & paid engines** | 12 engines | — | — | — | 0 (0) | 0 | 0 | Not queried (terms / account) |
| **Listing pages (plain fetch)** | 1 permitted TX electrical association directory (2 pages)¹ | 10 ext. links | 10 | 10 | 8 (10) | **2 / 8** (25.0%) | **2** (US = `on`; ~2–3 across all 10 links) | **2 / 8 (25.0% all; 2 / 6 = 33.3% HTML)** |
| **OpenStreetMap (Overpass)** | All of Texas (`craft=plumber`, `craft=electrician`) | 222 | 221 | 111 (121 pulled²) | 40 (45) | **7 / 40** (17.5%) → **~19–21** projected statewide | **7 / 40** sampled → **~19–21** projected across **all of Texas** | **7 / 40 (17.5% all; 7 / 25 = 28.0% HTML)** |
| **Overture Maps Places** (release `2026-11-18.0`) | 4 TX metros: Austin, DFW, Houston, San Antonio (~68% of TX pop; `plumbing`, `electrician`) | 4,565 | 4,486 open | **3,215** | 40 (54) *(10 per metro)* | **14 / 40** (35.0%: 12 on home + 2 on contact/about) → **~1,125** in 4 metros (**~1,655 statewide TX**) | **14 / 40** sampled → **~1,125** in 4 metros (**~1,655 statewide TX**) | **3 / 40 (7.5% all; 3 / 31 = 9.7% HTML)** |

**Notes on Brief B:**
1. A Texas plumbing association returned HTTP 403 on `/robots.txt` and received 0 page requests; the state electrical licensing portal timed out on `/robots.txt`. The Texas electrical contractors association allowed directory reading in `/robots.txt` and yielded 10 external domains (8 fetched, 1 page each: 4 useful text, 2 needs JS, 2 unreachable/error; 2 published US emails).
2. Exact statewide `craft=plumber|electrician` query returned 222 hits → 221 named → 120 any website → 111 distinct own-website domains (105 overlap with the 121-lead earlier pull sampled for page fetching). Of the 40 OSM Brief B sites fetched: 18 useful text without JS, 7 needs JS, 3 WAF/challenge, 2 `robots.txt` disallowed, 5 dead DNS, 5 HTTP/fetch errors.
3. Of the 40 Overture Brief B sites fetched: 28 useful text without JS (27 home + 1 subpage), 3 needs JS only (4 on home, 1 had a plain-HTML subpage), 4 WAF/challenge, 0 `robots.txt` disallowed, 1 dead DNS (NXDOMAIN), 4 HTTP/fetch/redirect errors.

---

### 4.3 Pooled JavaScript-dependency summary (evidence for Crawl4AI decision)

Pooling all **180 live business websites** fetched from Overture Maps and OpenStreetMap (excluding off-topic Wiby/Wikipedia citation links):

| Group | Sites tested | Useful text without JS | Needs JS only | WAF / bot challenge | `robots.txt` disallowed | Dead DNS (NXDOMAIN) | HTTP / connect / redirect error | Needs JS % (all sites) | Needs JS % (reachable HTML) |
|---|---:|---:|---:|---:|---:|---:|---:|---:|---:|
| **Brief A — Agencies** (Overture 60 + OSM 40) | 100 | 52 | 18 | 4 | 1 | 16 | 9 | **18.0%** | **25.7%** (18 / 70) |
| **Brief B — Trades** (Overture 40 + OSM 40) | 80 | 46 | 10 | 7 | 2 | 6 | 9 | **12.5%** | **17.9%** (10 / 56) |
| **All business sites pooled** | **180** | **98** | **28** | **11** | **3** | **22** | **18** | **15.6%** | **22.2%** (28 / 126) |

Key takeaway: **77.8% of reachable HTML business sites** already produce readable visible text with a plain Go HTTP fetch (`sitecheck.Read`). Of the 82 sites that did not produce useful text, **54 (65.9% of failures)** cannot be fixed by Crawl4AI anyway (22 dead domains, 18 HTTP/network errors, 3 `robots.txt` blocks, and 11 WAF/anti-bot challenges that the product refuses to evade).

---

## 5. Supply against capacity

Sending capacity targets from PRD-v2 §8 and §9.1:
- **Single mailbox (after 21-day ramp):** **20 first contacts/day** (~600/month; ~7,300/year).
- **Full sending pool (~10 warmed-up mailboxes):** **300 first contacts/day** (~9,000/month; ~109,500/year).

Because open datasets are a **stock** of businesses in target geographies rather than an infinite daily stream, supply is expressed as both **estimated qualified stock** (after an illustrative ~60%–70% brief-fit filter for staff-size and offer relevance) and **sustainable daily rate over a 90-day campaign horizon**.

| Source | Brief A (US/UK agencies) — projected qualified supply | Brief B (TX plumbers & electricians) — projected qualified supply | Feeds 20/day (1 mailbox)? | Feeds 300/day (full pool)? | Build it? |
|---|---|---|---|---|---|
| **SearXNG (free permitted engines)** | **0 leads** (0/day) | **0 leads** (0/day) | **No** (0%) | **No** (0%) | **No** (drop from R4 by default) |
| **Listing pages (`source.web.read as: listing`)** | **0** from tested association/wiki pages; ~5–20 per manually curated static page (<1–2/day) | **~2–3** from the tested TX electrical association page (<1/day) | **No** (supplement only) | **No** | **Yes (as scoped in CO-079)** — tiny incremental cost, useful when the owner supplies curated static lists |
| **OpenStreetMap (Overpass + Nominatim)** | **12** sendable in 4 metros; ~150–300 US nationwide (~2–3/day over 90 days) | **~19–21** sendable across **all of Texas** (<1/day over 90 days; 1 day of 1 mailbox) | **No** for either non-website brief | **No** | **Keep as-is** (already built for version 1 local retail/hospitality niches) |
| **Overture Maps Places** (verified via `sitecheck.Read`) | **~416** sendable in 2 US metros → **~10,000–15,000** sendable across top ~50 US metros (~**5,000–9,000 qualified**, or **~55–100/day** over 90 days; +~500–800 UK if owner turns `GB` to `companies_only`) | **~1,125** sendable in 4 TX metros → **~1,655 statewide TX** (~**1,000–1,250 qualified**, or **~11–14/day** over 90 days; **~11,000–14,000** nationwide US = **~120–155/day** over 90 days) | **Yes — Brief A easily** (8–15 months); **Yes — Brief B for ~2 months** in TX alone (18+ months nationwide US) | **Burst only** (~17–30 days US-wide for Brief A; ~3–4 days in TX alone / ~35–45 days US-wide for Brief B) | **Yes — build it** (highest-value R4 lead source; requires a new Overture source task) |

### What this means for 300/day volume (PRD-v2 §8 & §17)

Even with Overture Maps Places, **a single narrow niche in a single US state (Brief B in Texas) has ~1,000–1,250 qualified businesses with a live website and published email** — roughly 4 days of a 300/day pool. That is a market-size ceiling, not a software bug. Reaching 300/day sustainably across the fleet comes from running **up to five bots across different niches and broader geographies** (all `on` / `published_only` countries: US, IE, CA, AU, NZ, plus optional `companies_only` countries), and letting sending drop to match lead supply rather than lowering the bar (PRD-v2 §17).

Two additional data-quality findings matter for R4 implementation:
- **Overture dead-domain rate in agencies:** 23.3% (14/60) of Overture Brief A domains failed DNS resolution (NXDOMAIN), vs 2.5% (1/40) in Brief B Texas trades. Always run `sitecheck.Read` before qualifying a lead; dead domains drop out cheaply on DNS lookup before any HTTP read.
- **UK `companies_only` yield gap:** In Overture's two UK metros, 2,280 agencies had own websites, but only **236 (10.4%)** ended with a UK company legal form (`Ltd`, `Limited`, `PLC`, `LLP`) in Overture's primary name field. Combined with ~20% own-domain role-email rate, `companies_only` filters out ~98% of UK map/places rows. That is the intended safe behaviour of CO-048, and confirms why US (`on`) dominates Brief A supply.

---

## 6. Recommendations

### 6.1 Engine allowlist and fleet search pace (for CO-078)

- **Recommended allowlist:** **`[]` (empty) — drop SearXNG web search from R4.**
  - **Reason:** Zero free, unauthenticated, terms-permitted SearXNG engines produced a single qualified lead across 120 live queries. Every engine with real commercial web coverage (`google`, `bing`, `duckduckgo`, `startpage`, `brave`, `mojeek`, `qwant`, `yahoo`, `yandex`, `dogpile`, `swisscows`, `yep`) forbids automated scraping in its terms and/or `robots.txt`. Every permitted commercial API requires an account, API key, and/or payment (`braveapi`, `google cse`, `mojeek`, commercial `marginalia`). Per CO-069 and CO-078's owner-decision rule, the default when no free permitted engine is useful is to **drop web search from R4** (close CO-078 unbuilt, omit the `searxng` container and `search-net`, and leave `sources/web.HandleSearch` as a no-op).
- **Recommended fleet search pace (only if the owner overrides the default and accepts a keyed search API):**
  - **Best commercial API candidate:** **Brave Search API** (`braveapi`) — explicitly permits automated commercial queries, independent web index, 50 req/s ceiling, $5/1,000 queries with $5/month free credit (~1,000 queries/month).
  - **Fleet pace:** **1 search every 5 seconds fleet-wide** (12/min, plus a soft daily budget of ~30–100 searches/day across the fleet). At 5s spacing, five bots stay ~250x below Brave's 50 req/s technical limit, stay inside the $5/month credit at ~33 queries/day, and never burst upstream servers.
  - *(Note: If Wikimedia-only enrichment were ever enabled for non-lead reference lookups, pace at 1 request every 2 seconds fleet-wide with a descriptive User-Agent per Wikimedia's API Etiquette.)*

### 6.2 Build-or-not per source (for CO-079 and R4 planning)

| Source | Decision | Action for CO-079 / R4 |
|---|---|---|
| **SearXNG web search (`source.web.search`)** | **Do not build** (default) | Leave `HandleSearch` as the standalone no-op when `Searcher` is nil; close CO-078 unbuilt unless the owner approves a keyed API. |
| **Business site reading (`sitecheck.Read` / `source.web.read as: site`)** | **Build** | Proceed as specified in CO-073, CO-075, and CO-079. Reads 77.8% of reachable HTML sites cleanly and extracts published emails on 20%–35% of sampled sites. |
| **Owner-supplied listing pages (`source.web.read as: listing`)** | **Build (secondary source)** | Proceed as specified in CO-079, enforcing the fixed host blocklist in §1.2 so commercial directories and social platforms are never fetched. Document on the Strategy screen that only static, public, permitted listing pages work well in one hop. |
| **OpenStreetMap (Overpass + Nominatim)** | **Keep as-is** | Keep `sources/osm` and add CO-079's `evidence: quotes` routing so local map campaigns can run non-website briefs. Do not increase Overpass query frequency (stay within FOSSGIS's ~100 queries / 10 MB/day automated fair-use budget). |
| **Overture Maps Places** | **Build (new R4 task)** | Add an open-data `sources/overture` source querying Overture's public S3 GeoParquet Places release by bounding box and `taxonomy.primary`, deduplicating by normalised domain (dropping §1.2 shared hosts), and queueing `lead.evidence` / `sitecheck.Read` on each business's own website. **Never import Overture's `emails` column directly as a contact identity** — published addresses must still be verified on the lead's own site (PRD-v2 §8). Track Overture's 60-day S3 release retention by reading the current release tag from Overture's STAC catalogue rather than hardcoding one release date. |

### 6.3 Crawl4AI decision (for the owner)

- **Recommendation: Do NOT adopt Crawl4AI in R4.** Confirm the reversal of PRD-v2 §8, §12, and §15 and keep Go's `sitecheck.Read` (CO-073).
- **Evidence & trade-off:**
  - Plain Go fetch (`sitecheck.Read`) already extracts useful text from **77.8% of reachable HTML business sites** (98/126) and **54.4% of all sites tested** (98/180).
  - Only **15.6% of all tested sites** (28/180; 18.0% of agencies, 12.5% of trades) failed solely for needing JavaScript.
  - Another **30.0% of tested sites** (54/180) failed for reasons Crawl4AI cannot or must not solve (22 dead domains, 18 HTTP/network errors, 3 `robots.txt` blocks, 11 WAF/anti-bot challenges).
  - Adopting Crawl4AI to recover at most ~16% of sites adds a **2–4 GB RAM + 1–2 GB `/dev/shm`** Chromium container on the owner's machine, fetches untrusted sites **outside `sitecheck.NewSafeClient`'s SSRF/public-IP/2 MB guardrails**, duplicates extraction work the bot's model already performs, and introduces a modified Apache-2.0 licence requiring prominent attribution.
  - Because Overture Maps Places provides an abundant pool of own-website businesses, skipping the ~16% of JS-only SPAs is far simpler, safer, and lighter than running Crawl4AI. Revisit only if a future niche shows >50% JS-only business sites.
