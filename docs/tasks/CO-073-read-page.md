---
id: CO-073
title: Read one public page safely
milestone: R4
wave: 24
priority: P0
size: S
area: sitecheck
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-064]
owns: [internal/sitecheck/read*.go]
---

## Context
R4 reads pages to find leads (CO-079) and to quote evidence from a lead's own site (CO-075). `sitecheck`'s safe client already refuses private addresses, follows at most 5 checked redirects, stops a body at 2 MB and times out, and `Check` honours robots.txt, but there is no exported way to read one page. This task adds it without changing `Check`.

**Owner decision pending: Crawl4AI.** PRD-v2 §8, §12 and §15 adopt it for page reading. This plan reads pages in Go through the safe client instead, because Crawl4AI fetches outside that client, adds a browser container, and the model already does the extraction. This reverses a recorded decision, so it's the owner's call, revisited after CO-069 counts the pages that need JavaScript.

Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/sitecheck/read.go`, `internal/sitecheck/read_test.go`

## Change
1. **`Page` and `(*Checker).Read(ctx, rawURL)`,** through the checker's own client (the safe client in the product).
   - robots.txt for `*` is honoured on every read, as `Check` does: a disallowed page is an error and is never fetched.
   - A refused address, a timeout, a final status of 400 or above, or a page that isn't HTML is an error.
   - The body ends at 2 MB.
2. **`Text`:** visible text only. The contents of `script`, `style`, `noscript` and `template` are left out, and runs of whitespace become one space.
3. **`Links`:** absolute `http` and `https` addresses from `<a href>`, resolved against `FinalURL`, without fragments, de-duplicated, in page order, at most 200.
4. **`Emails`:** the published addresses on this page, by `Check`'s rule:
   - `mailto:` links and plain addresses in the text;
   - kept only on the page's own domain or a free-mail domain;
   - placeholders and image file names dropped;
   - de-duplicated, at most 5.

   Reuse `emails.go`'s helpers.
5. No job and no storage: the callers decide what to keep.

## Interfaces
- **Consumes:** `NewSafeClient`, the checker's robots.txt and address helpers.
- **Produces:** `sitecheck.Page`, `(*Checker).Read`.

## Constraints
- No JavaScript and no headless browser: a plain fetch and an HTML parse.
- `Check`'s behaviour doesn't change; only `read*.go` is yours.
- An error never carries page text.
- Tests use `httptest` servers and the dialer hook, as CO-013's do, with no sleeps (CO-066).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestReadReturnsVisibleTextAndLinks`
- [ ] `TestReadHonoursRobots`
- [ ] `TestReadRefusesPrivateAddresses`
- [ ] `TestReadStopsAtSizeCap`
- [ ] `TestReadKeepsOnlyPublishedEmails`
- [ ] `TestReadIgnoresScriptAndStyle`
- [ ] `make verify` is green.

## References
PRD-v2 §8 · architecture §3.1 (`sitecheck`) · architecture-fleet §14 · CO-013
