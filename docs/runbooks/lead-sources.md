# Lead sources and what they read

This runbook explains where Outreach finds leads, what each source sends over the network and keeps, what it refuses to fetch, where contact email addresses come from, and why web search is not included.

None of the built-in lead sources needs an account, a password, a paid subscription, or a terminal command. You choose which ones an agent uses on its **Strategy** screen ([strategy guide](../guide/strategy.md)).

## Summary of sources

| Source | Used when your approved strategy sets | Account or key needed | Cost |
|---|---|---|---|
| **OpenStreetMap map data** | **Places** and **Map categories** | None | Free |
| **Overture Maps places** | **Places** and **Overture categories** | None | Free (about 15 MB downloaded per area) |
| **Page reading (listing pages)** | **Pages to read** | None | Free (one model call per readable page) |
| **Page reading (a lead's own site)** | Every found lead with a website | None | Free (one model call when gathering quotes) |
| **Web search** | Not included in Outreach by default | Keyed search API if added later | Optional later choice |

---

## 1. OpenStreetMap map data

OpenStreetMap is a public world map maintained by contributors. It works best for street-front businesses such as shops, clinics, restaurants, and local venues.

### What it asks

- **Looking up a place name:** when you approve a strategy with **Places**, Outreach looks up each town, city, or region once through OpenStreetMap's public place search (**Nominatim** at `nominatim.openstreetmap.org`), restricted to that country. It sends at most **one request per second**, identifies itself generically as Outreach's lead finder (with none of your personal or business details), and saves the boundary ID and map box so the same place is not looked up again.
- **Finding businesses:** once every 24 hours for each active campaign with **Map categories**, Outreach sends one query per place (one request at a time, capped at 500 matches and a 90-second limit) to the public **Overpass API** (`overpass-api.de`). Each query asks only for map entries inside that boundary that match one of your categories (such as `amenity=dentist` or `shop=bakery`) **and** list a website.

### What it reads

- From Nominatim: the boundary ID and map box of the town, city, or region.
- From Overpass: each matching business's name, website address, and city, plus a published email tag only when that volunteer-mapped entry already lists both a website and an email tag (kept for compatibility with version 1; the agent still visits the business's own website next).
- **Licence:** OpenStreetMap data is licensed under the **Open Database Licence (ODbL 1.0)** ([openstreetmap.org/copyright](https://www.openstreetmap.org/copyright)). Storing leads inside your own private copy of Outreach on your computer is internal use, not redistributing a map database.

### What it never reads or fetches

- It never scrapes the OpenStreetMap website; it calls only the documented Nominatim and Overpass APIs.
- It never uses Nominatim for bulk street-address lookups.
- It never keeps map entries that lack a business name or lack a usable website.
- It never reads phone numbers, opening hours, building geometry, or contributor names.

---

## 2. Overture Maps places

Overture Maps Foundation publishes a free, open monthly dataset of places worldwide. In Outreach's R4 measurement ([R4 lead-supply report](../research/r4-lead-supply.md)), Overture Maps held **140 times** more design and marketing agencies with their own website than OpenStreetMap, and **29 times** more Texas plumbing and electrical businesses, making it the main source for offices, agencies, clinics, professional services, and trades.

### What it asks

- **No account and no key:** Outreach connects over anonymous HTTPS with no sign-up, token, or billing.
- **Always the newest monthly release:** Outreach reads the newest release pointer (`latest`) from Overture's official public catalogue (`https://stac.overturemaps.org/catalog.json`). Overture publishes a new Places release every month and deletes release files older than **60 days** from public cloud storage, so Outreach never pins a fixed release date that would expire.
- **About 15 MB downloaded per area:** the worldwide Places release is roughly 12 GB across about 16 compressed data files. Instead of downloading whole files, Outreach checks which file covers your chosen place's map box and fetches **only the slices overlapping your area** from Overture's public Amazon S3 storage (`overturemaps-us-west-2.s3.us-west-2.amazonaws.com`). Downloading a typical city or metropolitan area takes **about 15 MB** (around 375 partial requests).
- Every request carries a generic Outreach reader header and reveals nothing about your brief, profile, or mailboxes.

### What it reads

- Only open businesses inside your place's map box whose category matches one of your strategy's **Overture categories** (such as `dental_clinic`, `design_service`, or `home_service`) and that publish an `http://` or `https://` website.
- Only the fields needed to identify the business and queue its website for reading: place ID, primary name, category, website list, first address's city and two-letter country code, operating status, confidence score, and map box.
- Results are sorted highest confidence first, keeping up to **200 new leads per area on each daily run**, with only the website's main address (such as `https://example.com`) stored on the lead. If a future monthly Overture release removes or changes the format of one of those fields, Outreach stops that fetch cleanly rather than guessing.
- **Licence:** Overture Maps' Places theme is published under permissive open licences: **CDLA-Permissive-2.0** (covering Meta, Microsoft, PinMeTo, and directory contributors), **Apache-2.0** (covering Foursquare Open Source Places), and **CC0-1.0** (covering AllThePlaces), with **no OpenStreetMap data and no share-alike requirement** ([docs.overturemaps.org/attribution](https://docs.overturemaps.org/attribution/)). Using the data inside Outreach places no obligation on you.

### What it never reads or fetches

- **It never reads email addresses, phone numbers, or social media links from Overture** (Overture's email field is not downloaded at all). Every Overture lead starts with zero contact addresses; addresses come only from visiting the business's own website afterwards.
- It never follows data links to any server other than Overture's official S3 bucket (or the catalogue's own host).
- It never downloads slices outside your strategy's places, temporarily or permanently closed businesses, or places without a website.

---

## 3. Page reading: listing pages and a lead's own site

Outreach reads public web pages directly over plain HTTP and HTTPS without opening a browser window, running JavaScript, saving cookies, or signing in. Every request is restricted to public internet addresses (refusing private, local, or home-network addresses on every redirect), follows at most 5 redirects, times out after 15 seconds, and stops reading after **2 MB**.

### Listing pages the strategy names

- **What it asks and reads:** once every 24 hours per active campaign, Outreach fetches **only** the exact `http://` or `https://` URLs written under **Pages to read** in your approved strategy (up to 20 pages, such as a public trade-association member list at `https://example.com/members`). It strips scripts and styling, takes the visible text and up to 200 links on that page, and sends them in one call to your sorting and extraction model to list the businesses named there alongside each business's own website link. Each eligible website link is then queued to be read as a business's own site.
- **What it never reads or fetches:**
  - Never reads any page as a business listing unless your approved strategy explicitly names that URL.
  - **Never keeps email addresses printed on a listing page;** any address on a listing page is dropped.
  - Never follows links to shared platforms or commercial directories (see section 4), and never crawls next-page links or sub-pages of the listing site unless you listed their URLs yourself.
  - Never saves or logs the listing page's raw text.

### A lead's own site

Every lead found through OpenStreetMap, Overture Maps, or a listing page has its own website read before it can qualify:

- **What it asks and reads:**
  - **Confirming a site from a listing page:** reads the linked home page to verify that it belongs to a single business (not a news article or another directory), extracts the business's name and city, and sets its country **only if a postal address appears word for word on that page**. If no postal address appears on the page, the lead's country stays blank and Outreach never enrols it in cold email.
  - **Gathering quotes** (**Quotes from the lead's own site**): reads the business's home page plus up to **2 links on the same domain** whose path mentions `about`, `services`, `team`, `work`, or `contact` (at most **3 pages** in total). Sends their visible text to your extraction model for one call, keeps at most **5 exact quotes** that appear **word for word** on those pages (tagged as **What they do**, **Who they serve**, or **Visible need**), and collects published email addresses from those pages.
  - **Running a website check** (**Website check**): reads the home page (plus at most one same-site `contact`, `about`, `impressum`, or `kontakt` link for published email addresses) and checks HTTPS, phone layout, load speed, broken images or files, outdated footer year, and old website platforms.
- **What it never reads or fetches:**
  - Never follows links that leave the business's own domain while gathering quotes or checking a site.
  - **Never stores or logs the full text of a business's website;** page text goes to your model for that single extraction call and is discarded, keeping only the verified word-for-word quotes (up to 5) or website-check findings.
  - Never fills in or submits contact forms, runs scripts, or attempts to get past a login screen, paywall, or anti-bot challenge.

---

## 4. `robots.txt`, and platforms and directories never fetched

### `robots.txt` on every page read

Before Outreach fetches any listing page or any page on a lead's own website, it requests `/robots.txt` on that site and checks the rules written for `*` (all automated crawlers), following the internet standard ([RFC 9309](https://www.rfc-editor.org/rfc/rfc9309)):

- Between matching `Allow` and `Disallow` path rules, the longest (most specific) rule wins, and `Allow` wins a tie of equal length.
- Wildcard rules in `Disallow` are applied conservatively so Outreach may skip an allowed page when a pattern is broad, and wildcard `Allow` rules are ignored so a wildcard never overrides a block.
- When `robots.txt` disallows a page, Outreach skips it without fetching the page.

### Shared platforms and commercial directories never fetched

Outreach keeps a built-in blocklist of shared platforms, social networks, review portals, maps, marketplaces, and commercial business directories. Even if you paste one into **Pages to read**, or a listing page links to one, Outreach **never fetches** it (or any subdomain of it):

- **Social and video networks:** `facebook.com` (`fb.com`), `instagram.com`, `linkedin.com`, `x.com` (`twitter.com`), `tiktok.com`, `youtube.com` (`youtu.be`), `pinterest.com`, `reddit.com`, `nextdoor.com`, `vimeo.com`, `threads.net`, `wa.me`.
- **Commercial directories, review sites, and marketplaces:** `yelp.com` (and `.co.uk`, `.ca`, `.com.au`), `tripadvisor.com` (and `.co.uk`), `yellowpages.com` (and `.ca`, `.com.au`), `yp.com`, `yell.com`, `superpages.com`, `manta.com`, `bbb.org`, `angi.com`, `angieslist.com`, `thumbtack.com`, `houzz.com`, `homeadvisor.com`, `checkatrade.com`, `bark.com`, `clutch.co`, `goodfirms.co`, `sortlist.com`, `designrush.com`, `trustpilot.com`, `g2.com`, `capterra.com`, `foursquare.com`, `mapquest.com`, `chamberofcommerce.com`, `dnb.com`, `zoominfo.com`, `apollo.io`, `crunchbase.com`, `kompass.com`, `glassdoor.com`, `indeed.com`.
- **Search engines, maps, and stores:** `google.com` (and `.co.uk`, `.ca`, `.com.au`, `g.page`, `goo.gl`), `bing.com`, `apple.com`, `amazon.com` (and `.co.uk`), `etsy.com`, `ebay.com` (and `.co.uk`).
- **Shared website builders, portfolios, and link pages:** `linktr.ee`, `behance.net`, `dribbble.com`, `medium.com`, `github.com`, `business.site`, `wix.com`, `wixsite.com`, `wordpress.com`, `blogspot.com`, `squarespace.com`, `godaddysites.com`, `weebly.com`.

These hosts are skipped for two reasons: commercial directories and social networks forbid automated scraping in their terms of service, and shared website builders host thousands of unrelated businesses under one parent domain rather than giving a business its own domain.

---

## 5. Contact addresses come only from a lead's own site

Outreach never guesses email patterns (such as `first@example.com`), never buys or queries lead-enrichment databases, and never harvests addresses from directories:

- **From the business's own website:** when Outreach reads a lead's own pages, it collects up to 5 email addresses published in `mailto:` links or visible page text, keeping only addresses at that business's own domain (such as `hello@clinic.example.com` on `clinic.example.com`) or at a standard free-mail provider when the business publishes one on its site. Template placeholder domains (`example.com`, `domain.com`, `email.com`) and image filenames (`logo@2x.png`) are ignored.
- **Never from a map dataset or a listing page:** Overture Maps' email field is never downloaded, and email addresses appearing on a listing page are always thrown away. A lead from Overture Maps or a listing page gets an email address only when Outreach visits that business's own website and finds one published there. (OpenStreetMap entries must also have their own website; the only map exception is a version 1 rule that records a published email tag if an OpenStreetMap entry with a website already carries one, alongside any addresses read from the site itself.)

Without a published email address, a lead is never enrolled in an email campaign.

---

## 6. Why there is no web search

Every agent's **Strategy** screen notes that **Web search is not set up on this agent**, and offers **Places**, **Map categories**, **Overture categories**, and **Pages to read** rather than search phrases.

Before R4 was built, Outreach checked the current terms, `robots.txt` files, and live lead yield of candidate search engines ([R4 lead-supply report](../research/r4-lead-supply.md)):

1. **Mainstream web search engines forbid automated scraping.** Google, Bing, DuckDuckGo, Startpage, Brave Search's web pages, Mojeek's web pages, Qwant, and Yahoo all forbid automated querying or scraping in their terms of service or `robots.txt` (and Yandex and Marginalia's free public tier forbid commercial use). Outreach never scrapes services that forbid automated access and never tries to bypass anti-bot blocks, so none of those engines can be queried without an official API agreement.
2. **Free engines that allow automated access found zero qualified leads.** Across 120 live test searches for sample agency and trades briefs, the four free, no-account search sources whose rules permit automated queries (Wikipedia, Wikidata, YaCy, and Wiby) returned **0 qualified business leads**.
3. **Useful search APIs require an account and a paid key.** Services that explicitly permit commercial automated search, such as the Brave Search API, Google's Custom Search JSON API, Mojeek's paid API, or Marginalia's commercial subscription, require opening an account, storing an API key, and paying per thousand queries beyond any small monthly credit.

Because Overture Maps Places, OpenStreetMap, and owner-named listing pages supply real business websites at zero cost and with no account, Outreach leaves web search out by default instead of shipping a broken free search box or requiring a paid key on day one. Connecting an optional keyed search API (paced gently across all agents) stays your later choice if you ever want search phrases alongside map data and listing pages.

---

## Sources

Checked on **1 December 2026**:

| Source | What it covers |
|---|---|
| [OpenStreetMap Copyright and Licence](https://www.openstreetmap.org/copyright) | ODbL 1.0 licence terms for OpenStreetMap data |
| [Nominatim Usage Policy](https://operations.osmfoundation.org/policies/nominatim/) | Maximum of 1 request per second, identifying header, caching results, no bulk geocoding |
| [Overpass API Usage Policy](https://dev.overpass-api.de/overpass-doc/en/preface/commons.html) | Public server fair-use limits (~100 automated queries and 10 MB per day), sequential queries, identifying header |
| [Overture Maps Places Guide](https://docs.overturemaps.org/guides/places/) and [Getting Data](https://docs.overturemaps.org/getting-data/) | Monthly Places releases via Overture's public catalogue (`stac.overturemaps.org`), anonymous cloud access, and 60-day file retention |
| [Overture Maps Attribution and Licensing](https://docs.overturemaps.org/attribution/) | Places theme licensed under CDLA-Permissive-2.0, Apache-2.0, and CC0-1.0, with no ODbL share-alike data |
| [RFC 9309: Robots Exclusion Protocol](https://www.rfc-editor.org/rfc/rfc9309) | Matching `User-agent: *`, longest-path precedence, and `Allow` winning ties |
| [R4 lead-supply report](../research/r4-lead-supply.md) | Search engine terms review, 120-query free-engine test, Overture vs OpenStreetMap supply counts, and commercial directory blocklist |
