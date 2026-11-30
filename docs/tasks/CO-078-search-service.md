---
id: CO-078
title: The search container and the fleet's search API
milestone: R4
wave: 25
priority: P0
size: M
area: fleet
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-069, CO-071]
owns: [docker-compose.yml, deploy/**, install.sh, .env.example, internal/fleet/search/**, internal/fleet/api/**, internal/fleet/app/wire.go, internal/fleet/app/app.go, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go]
---

## Context
**Dropped from R4 (PM, 2026-12-01).** CO-069 found no free search engine that allows automated use and yields leads, so web search is dropped, as the owner's recorded default says. The issue is closed as not planned. This spec stays as the design if the owner later accepts a keyed search API.

Bots need web search to find leads outside map data (PRD-v2 §8 and §12), but they must never reach the search service themselves (invariant 21). SearXNG runs as a fleet service on its own network, and bots ask the fleet, which keeps one pace for all of them. CO-069 gives the engine allowlist and the pace; CO-071 made the shapes and the bot's client.

**First confirm, with links in the PR:** SearXNG's current documentation (JSON output, the settings file's keys, the limiter, the secret-key variable, engine selection), its licence, its memory needs on both processor families, and a current image tag. AGPL is likely: it stays a separate, unmodified, optional service pulled from its publisher (PRD-v2 §17).

**Owner decision:** if CO-069 found no engine that is permitted, free and useful, the default is to drop web search from R4. The PM then closes this task unbuilt, and CO-079 builds page reading only.

Names and rules: architecture-fleet §14.5 (drafted in `docs/plans/r4/architecture.md`).

## Target
`docker-compose.yml`, `deploy/searxng/settings.yml`, `deploy/compose_test.go`, `deploy/install_test.go`, `install.sh`, `.env.example`, `internal/fleet/search/` (new), `internal/fleet/api/api.go`, `internal/fleet/app/wire.go`, `internal/fleet/app/app.go`, `cmd/outreach/fleet.go`, and their tests.

## Change
1. **Compose:**
   - a `searxng` service: image pinned by tag, `container_name: searxng`, label `outreach.role: service`, no published port, restarting unless stopped, and `deploy/searxng/settings.yml` mounted read-only;
   - its secret key from `OUTREACH_SEARCH_SECRET`;
   - a network `search-net` joining `searxng` and `fleet` only;
   - `OUTREACH_SEARCH_URL` set for `fleet`.
2. **`deploy/searxng/settings.yml`:** JSON output on, image proxy and favicons off, limiter off, and only the allowlisted engines enabled. No secret in the file.
3. **`install.sh`** adds `OUTREACH_SEARCH_SECRET` (32 random bytes in hex) once, as it does the tokens; a re-run leaves it alone. `.env.example` names it.
4. **`fleet/search`:**
   - `New(baseURL, engines, hc, clock)` and `Search(ctx, r)` ask SearXNG's JSON interface, naming only the allowlisted engines and the request's country.
   - It keeps only `http` and `https` results from allowlisted engines, mapped to `SearchResult`.
   - One pace for the whole fleet: a search before the pace is due gets `fleetclient.ErrRateLimited` without calling SearXNG.
   - No answer, a 5xx or a reply that isn't JSON is `fleetclient.ErrUnreachable`.
5. **`fleet/api`:** `New(st, tokens, opts ...Option)` and `WithSearch`. `POST /api/v1/search` takes the bot's own token, and `Slot` must be that token's (403 otherwise). It answers 429 on `ErrRateLimited`, 503 when search isn't set up or SearXNG doesn't answer, and 200 with the `SearchResult`.
6. **The fleet service:**
   - `cmd/outreach/fleet.go` reads `OUTREACH_SEARCH_URL` into `fleet/app.Config`;
   - `wire.go` builds `search.New` with the allowlist when it is set;
   - `app.go`'s `API()` passes `WithSearch`.

## Interfaces
- **Consumes:** `fleetclient.SearchRequest`, `SearchHit`, `SearchResult`, `ErrRateLimited`, `ErrUnreachable`; the API's token check; CO-069's allowlist and pace.
- **Produces:** the `searxng` container and `search-net`, `OUTREACH_SEARCH_SECRET`, `OUTREACH_SEARCH_URL`, `fleet/search.New`, `(*search.Client).Search`, `fleet/api.WithSearch`, and `POST /api/v1/search`.

## Constraints
- **Invariant 21:** no bot joins `search-net`, and the fleet's API is the only way to search.
- Only allowlisted engines, at one pace across every bot.
- A search query is never logged at Info and never stored in `fleet.db`.
- No published port, account or key.
- Every existing compose, install and upgrade test passes, and a second install run changes no data.
- macOS and Linux, both processor families, any Docker runtime.
- Never contact a real person or a live account; tests use in-process fakes (an `httptest` SearXNG).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSearchNeedsTheBotsToken`
- [ ] `TestSearchKeepsOneFleetPace`
- [ ] `TestSearchAsksOnlyAllowlistedEngines`
- [ ] `TestSearchUnavailableIs503`
- [ ] `TestComposeSearchReachableOnlyByFleet`
- [ ] `TestInstallAddsSearchSecretOnce`
- [ ] `make verify` is green.

## References
PRD-v2 §8, §12, §15 and §17 · architecture-fleet §2, §3, §6 and §14.5 · CO-069
