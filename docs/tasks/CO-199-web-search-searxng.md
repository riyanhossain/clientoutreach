---
id: CO-199
title: Web search for verification: the SearXNG service and the Searcher
milestone: R9
wave: 58
priority: P0
size: L
area: verify
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-188, CO-193, CO-197]
owns: [internal/searxng/**, deploy/searxng/**, docker-compose.yml, deploy/compose_test.go, cmd/outreach/serve*.go, internal/app/build*.go, deploy/compose_searxng_test.go]
---

## Context
The owner decided (2026-12-11) that web search is part of verifying a lead, through a self-hosted SearXNG. R4's research (`docs/research/r4-lead-supply.md`) found that the engines SearXNG queries do not allow automated queries, and R4 dropped search for that reason. The owner chose it for R9 knowing that, as an accepted risk, within the limits below. Those limits are the task.

CO-197 already uses a `verify.Searcher` when it has one, caps a lead at 3 queries, caches results for 30 days, and carries on when search fails. This task builds the service and the real Searcher.

## Target
SearXNG as a service in the Compose stack, and `internal/searxng`, a client that implements `verify.Searcher` (architecture-r9 §6.5).

## Change
**First read SearXNG's current documentation and cite it in the PR:** JSON output, the settings file's keys, engine selection, the limiter, the secret key, its licence, a current image tag, and what it sends to an engine by default (its user agent in particular). Measure its memory on both processor families and put the figure in the PR.

1. **The service** in `docker-compose.yml`:
   - `searxng`, the official image pinned by tag, `container_name: searxng`, label `outreach.role: service`;
   - on the internal network with `outreach` only. No published port, in any profile;
   - `mem_limit: 512m`, a `cpus` limit, the hardened defaults the other services use, and `restart: unless-stopped`;
   - its settings mounted read-only from `deploy/searxng/settings.yml`;
   - `outreach` gets `OUTREACH_SEARXNG_URL: ${OUTREACH_SEARXNG_URL:-http://searxng:8080}`.
2. **`deploy/searxng/settings.yml`,** kept small so it can be reviewed:
   - JSON output on; the image proxy, favicons, autocomplete and metrics off;
   - its own rate limiter off, because only `outreach` calls it;
   - **a small fixed list of engines, every other engine disabled.** Choose them, and give one line of reason for each in the PR. Candidates: `duckduckgo`, `bing`, `brave`, `mojeek`, `wikipedia`;
   - nothing that hides who is asking: no proxies, no rotation of addresses, no captcha solving, and no change to the user agent it sends. If an engine blocks or errors, SearXNG suspends it by its own rules, and we change nothing to get around that.
3. **The secret key.** SearXNG needs one to start. It must not be in git, and the owner must not have to do anything. Find the way its current image supports that. If there is none, `ask`.
4. **`internal/searxng`:** `New(baseURL string, hc *http.Client, c clock.Clock) *Client`, with `Search(ctx, query) ([]verify.Result, error)`.
   - It asks `GET <base>/search?q=…&format=json`, with a 10-second timeout and a limit on the size of the answer it reads, and returns at most 10 results: title, address and snippet.
   - **One search at a time, and at least 2 seconds between searches,** across every agent. The wait is injected, so tests don't sleep.
   - No retry. An error status, a timeout, or an answer that is not the expected JSON is an error, which verification treats as "search unavailable".
5. **One client for the install.** `serve.go` reads `OUTREACH_SEARXNG_URL`. Unset or empty, search is off and no client is built. Set, it builds one client and hands the same one to every agent through `app.Options.Searcher`, so the pace holds across agents. `wire.go` passes it to `verify.WithSearcher`.
6. **Out of scope:** search as a source of leads (`source.web.search`) and `strategy.WithWebSearch` stay off. R9 searches only to verify a lead it already has.

## Interfaces
- **Produces:** the package `internal/searxng`; `app.Options.Searcher`; the Compose service `searxng`; the variable `OUTREACH_SEARXNG_URL`.
- **Consumes:** `verify.Searcher`, `verify.Result`, `verify.WithSearcher` (CO-197).
- `docker-compose.yml` and `deploy/compose_test.go` come to this task from CO-193, and `serve.go` and `build.go` from CO-188. Add to them; change nothing those tasks set.
- `install.sh` and the Dokploy guide need no step for search. CO-194 mentions its memory.

## Constraints
- **We never route around a block.** No captcha solving, no proxy, no rotation, no disguised user agent, no retry loop. This is a recorded limit of the owner's decision.
- SearXNG is never published and is reached only by `outreach`. The service controls no container directly; the Docker proxy rule (invariant 12) is unchanged.
- Free and open source only. SearXNG is AGPL: it runs as its own unmodified container, and nothing of it is linked into the binary. Confirm that in the PR.
- No key, account or paid API.
- `internal/searxng` imports `verify` for the two types only. It holds no agent's data.
- Tests use an `httptest` server. No test starts SearXNG or reaches a search engine.
- No migration: the cache table is CO-197's.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSearchReturnsTitlesAddressesAndSnippets`, against a fake SearXNG answer.
- [ ] `TestSearchesRunOneAtATimeAtLeastTwoSecondsApart`: two agents' searches through one client.
- [ ] `TestAnErrorStatusATimeoutAndBadJSONAreErrors`, and nothing is retried.
- [ ] `TestWithNoURLNoClientIsBuiltAndVerificationRuns`.
- [ ] `TestSearxngIsNeverPublished` and `TestSearxngIsCappedAt512MB` in `deploy/compose_test.go`.
- [ ] `TestSearxngSettingsEnableOnlyTheListedEngines`: the settings file is read and every other engine is off.
- [ ] `TestSearxngSettingsTurnJSONOnAndTheLimiterOff`.
- [ ] `TestSearxngSettingsSetNoProxyAndNoUserAgent`.
- [ ] The PR holds: the pinned tag, the engines and a reason for each, the measured memory on both processor families, and what SearXNG sends to an engine by default.
- [ ] `make verify` is green.

## References
architecture-r9 §2 (decision 9), §6.5, §12 (R9-8), §16 · `docs/research/r4-lead-supply.md` · architecture-fleet §14.5 (the R4 design this replaces)
