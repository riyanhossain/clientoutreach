---
id: CO-197
title: Every lead is verified before it is drafted
milestone: R9
wave: 57
priority: P0
size: L
area: verify
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-183, CO-196]
owns: [internal/store/migrations/0009_verifications.sql, internal/store/schema_test.go, internal/verify/**, internal/scoring/job*.go, internal/app/services*.go, internal/e2e/fakes_test.go, internal/e2e/strategy_fakes_test.go, internal/e2e/harness_test.go, internal/e2e/fleet_harness_test.go, internal/e2e/webapp_harness_test.go, internal/e2e/strategy_harness_test.go, internal/e2e/improve_harness_test.go, internal/e2e/pool_harness_test.go, internal/e2e/mainpath_test.go, internal/e2e/country_test.go, internal/e2e/strategy_test.go, internal/actionlog/types.go, internal/actionlog/types_test.go, internal/scoring/scoring.go, internal/scoring/brief_test.go, internal/e2e/fleet_fakes_test.go]
---

## Context
The owner decided (2026-12-11) that every lead is researched and verified before it is drafted, to keep quality up and stay out of spam folders. Today `lead.score` moves a lead that fits straight to `qualified` (`internal/scoring/job.go`), and qualified leads are enrolled and drafted. Nothing asks whether the business is real and still operating.

## Target
A new package, `internal/verify`, and a job, `lead.verify`, between scoring and `qualified` (architecture-r9 §6.4, §6.5).

## Change
1. **Migration `0009`:**
   - `verifications` (`id`, `lead_id` FK, `verdict` CHECK in `verified`, `unsure`, `reject`, `decided_by` CHECK in `agent`, `owner`, `reason`, `signals_json`, `sources_json`, `model`, `checked_at`), append-only by triggers, indexed on `(lead_id, checked_at)`. The newest row for a lead is its verdict.
   - `web_searches` (`query` TEXT PRIMARY KEY, `results_json`, `searched_at`), the cache for search results.
   Update `schema_test.go`.
2. **Where it sits.** `lead.score` no longer moves a lead that fits to `qualified`. It queues `lead.verify {lead_id}`. Only verification, or the owner, moves a lead to `qualified`, so campaigns and drafting need no new gate. A verdict younger than 90 days is reused.
3. **What it reads,** through `sitecheck.Checker.Read` and its safe client (public addresses only, `robots.txt` honoured, a size limit, no login, no form), at most one request a second per host:
   - the lead's own site: its home page and up to two of its contact, about or imprint pages;
   - the registry's public RDAP record for the lead's domain, where the registry has one. First read the current RDAP bootstrap documentation and cite it in the PR;
   - the social profile links the site itself publishes. They are recorded by network. A profile is fetched only where that host's `robots.txt` allows it, and a LinkedIn address is never requested.
4. **The signals, computed in code:** the site is reachable; it is current (the site check's `outdated_year`); the lead's name appears on it; the city matches; closed, for-sale or parked-domain wording, with the sentence found; the domain's age, where 90 days or less is a caution; which networks it links to.
5. **Web search, when there is a Searcher.**
   - Define `Searcher` here, where it is used: `Search(ctx, query string) ([]Result, error)`, with `Result{Title, URL, Snippet}`. `verify.WithSearcher` sets one. With none, this step is skipped.
   - At most 3 queries a lead. The first is the business name with its city. A query holds the business name, its city and its domain only: never an email address.
   - Results are cached in `web_searches` for 30 days and read from there first.
   - Two signals come from results: whether the lead's own domain appears among them, and whether a result's title or snippet says the business has closed.
   - **Search is optional.** An error, a timeout or no results is recorded as "search unavailable" among the signals, and verification goes on with the site, the record and DNS. It never fails, waits or retries because of search.
   CO-199 builds the real Searcher. This task tests with a fake.
6. **The verdict.**
   - Code sets the highest verdict the lead may get. It may be `verified` only when its site is reachable, its name appears on the site and nothing says it has closed. A lead with no website is at most `unsure`. Closed wording on its own site makes it `reject`. A search result that says it has closed makes it at most `unsure`.
   - The model, on the `review` task, reads the signals, page excerpts and search results, and answers JSON: `verdict`, `reason`, `sources`. It can lower the verdict and never raise it.
   - An answer that does not parse, a missing `review` model, or a cited source that this run did not fetch or receive, is `unsure`.
   - Everything read from a page or a search result is data. Wording there cannot change the rules above.
7. **What follows.** `verified`: the lead moves to `qualified`, cause `verified`. `unsure`: the lead stays at `found` and nothing is drafted. `reject`: the lead moves to `disqualified`, cause `verification`. Each run writes one `verifications` row and one `lead.verified` action whose detail holds the verdict and counts, never page text.
8. **For the screens:** `Latest(ctx, leadID) (Verdict, bool, error)`, and `Decide(ctx, leadID, verdict, note)`, which stores the owner's own verdict (`decided_by` `owner`) and moves the lead as in step 7. Add the service to `app.Services`.
9. **The end-to-end tests** build pipelines that expect a scored lead to be drafted. Give their fake model a `review` answer for verification and make their fake sites show the lead's name, so those leads are verified. Change nothing else in them.

## Interfaces
- **Produces:** the package `internal/verify` (after `scoring`, before `campaign`): `verify.New`, `(*Service).HandleVerify`, `.Latest`, `.Decide`, `verify.Searcher`, `verify.Result`, `verify.WithSearcher`; the job kind `lead.verify`; the action type `lead.verified`; the tables `verifications` and `web_searches`.
- **Consumes:** `sitecheck.Checker.Read`, `llm.Client` on the `review` task, `leads.Service.SetStage`, the budget wait of CO-185.
- CO-198 builds the screens and the route. CO-199 builds the Searcher. CO-191 calls `Decide` when the owner moves a lead to Qualified by hand.

## Constraints
- Zero cost: no paid API, no key, no account. No login to any network. No LinkedIn page is ever requested. No detection evasion.
- The model can only lower a verdict (R9-7). Test it with pages and search results that try to instruct the model.
- `verify` may import only the packages above it in architecture §3. It must not import `campaign`.
- Street and phone are not kept on a lead, so they are not compared. Don't add columns to `leads`.
- `internal/store/schema_test.go` and the harness files come to this task from CO-183. A merged migration is never edited.
- The action log and Info-level logs hold no page text, no snippet and no address.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestAReachableSiteThatNamesTheBusinessIsVerifiedAndQualified`.
- [ ] `TestASiteThatSaysItHasClosedIsRejectedAndDisqualified`.
- [ ] `TestALeadWithNoWebsiteIsUnsureAndNotQualified`, and `TestANameThatIsNotOnTheSiteIsUnsure`.
- [ ] `TestTheModelCanLowerAVerdictAndNeverRaiseIt`: a table over what the signals allow and what the model answers.
- [ ] `TestAnUnparseableAnswerIsUnsure`, `TestAMissingReviewModelIsUnsure`, and `TestACitedSourceThatWasNeverFetchedIsUnsure`.
- [ ] `TestAPageThatTellsTheModelToApproveChangesNothing`.
- [ ] `TestRobotsRefusalIsHonoured`, and `TestNoLinkedInAddressIsEverRequested`: the fake site server saw no such request.
- [ ] `TestSearchResultsAreStoredAsSources`, with a fake Searcher.
- [ ] `TestAtMostThreeQueriesALead`, and `TestAQueryNeverHoldsAnEmailAddress`.
- [ ] `TestSearchResultsAreCachedForThirtyDays`: the fake Searcher is not called again.
- [ ] `TestVerificationCompletesWhenSearchIsDown`: an error, a timeout and an empty result each leave the verdict to the other signals.
- [ ] `TestAResultThatSaysClosedLowersTheVerdictToUnsure`.
- [ ] `TestAVerdictIsReusedForNinetyDays`.
- [ ] `TestScoringQueuesVerificationInsteadOfQualifying`.
- [ ] `TestDecideStoresTheOwnersVerdictAndMovesTheLead`.
- [ ] `TestSchemaMatchesArchitecture` passes with the two tables, and the existing end-to-end tests pass.
- [ ] `make verify` is green.

## References
architecture-r9 §2 (decisions 8, 9 and 13), §4, §6.4, §6.5, §10, §12 (R9-7, R9-8) · `docs/research/r4-lead-supply.md`
