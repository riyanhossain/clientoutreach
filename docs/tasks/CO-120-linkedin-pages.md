---
id: CO-120
title: LinkedIn's pages
milestone: R6
wave: 38
priority: P0
size: L
area: browser
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-116]
owns: [internal/fleet/browser/linkedin/**]
---

## Context
LinkedIn comes first among the browser networks (PRD-v2 §16): finding posts, commenting, connection requests and messages go through the owner's signed-in browser (PRD-v2 §11.2).

**Platform terms (an owner decision):** LinkedIn's User Agreement forbids bots and other automated means of accessing the service, scraping it, and sending messages or comments. An account used this way may be restricted or banned. The owner accepts that per account (R6-10); this task builds the means and decides nothing about using it.

No agent may sign in or load a logged-in page, so the flows are written against **synthetic saved pages** modelled on LinkedIn's current public markup. The owner's `read_only` period is their first meeting with real pages, and a page the flows don't recognise stops the account (`page_changed`) instead of guessing. Names and rules: architecture-fleet §16.3, §16.5 and §16.8.

## Change
1. **Check LinkedIn's current help pages** for the limits these actions face: comment length, connection-note length, and whether a free account can add a note. Cite each with the date read in the PR. Text over a limit is refused before acting, wrapping `browser.ErrNotSent`.
2. **`linkedin.New()`**, a `browser.Network`:
   - `Name` is `linkedin`, and `Hosts` is `www.linkedin.com`.
   - `SignedIn` reports whether the page shows a signed-in account.
   - `Read` `search` returns up to 20 posts for the phrase: address, author name, handle (`in/<id>` in lower case), text, time and external id.
   - `Read` `inbox` returns items since `Since`: messages in conversations, replies to the account's comments, and accepted connection requests, each with its person's handle. `FromSelf` is set for the account's own messages.
   - `Act` `comment` comments on a post at `Target`, which must be a post address on LinkedIn's host. `connect` sends a connection request to the handle, with the text as its note. `message` writes to the handle.
3. **Stops** (R6-4), found by address and by page content:
   - `login` (a sign-in page or wall), `verification` (a checkpoint, a code request or a captcha), `warning` (a notice about unusual activity or restriction), and `page_changed` (a page missing what a step expects).
   - Any stop before the final click wraps `browser.ErrNotSent` around a `*browser.StopError`. After the final click, any error is an unknown outcome.
   - Nothing retries, solves or works around a stop.
4. **Selectors in one file**, `selectors.go`, so a layout change is one edit. Fixtures live in `testdata` and are synthetic, with example names only.
5. Nothing logs from a page.

## Interfaces
- **Consumes:** `browser.Page`, `browser.Network`, `browser.StopError`, `browser.ErrNotSent` and `browsertest` (CO-116); `fleetclient.Act`, `Read` and `ReadItem` (CO-112).
- **Produces:** `linkedin.New` and its `*Network`.

## Constraints
- Synthetic fixtures only: no captured real page (one would hold other people's data), and no real names or handles (AGENTS rule 6).
- No detection evasion: no randomised pointer paths, no fingerprint changes, nothing that hides automation (PRD-v2 §3). Pacing is the guard's job, not this package's.
- Never sign in to a real account or load linkedin.com from a test.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSignedIn`
- [ ] `TestSearchReadsPosts`
- [ ] `TestInboxReadsSinceAndMarksTheAccountsOwnMessages`
- [ ] `TestCommentClicksPostOnce`
- [ ] `TestConnectAddsTheNote`
- [ ] `TestMessageSends`
- [ ] `TestEachStopIsFoundBeforeSending` (table: sign-in wall, checkpoint, captcha, unusual-activity warning)
- [ ] `TestUnknownPageIsPageChanged`
- [ ] `TestTargetOffLinkedInIsRefused`
- [ ] `TestTextOverTheLimitIsRefused`
- [ ] `make verify` is green.

## References
PRD v1 §5.5, §5.8 and §6.4 · PRD-v2 §3, §11.2 and §16 · architecture-fleet §16.3, §16.5, §16.8 and §16.11
