---
id: CO-116
title: The fleet drives a browser
milestone: R6
wave: 37
priority: P0
size: M
area: browser
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-110, CO-112]
owns: [internal/fleet/browser/*.go, internal/fleet/browser/browsertest/**]
---

## Context
The fleet is a browser's only client (R6-1). This task is the driver every network uses, plus the fakes that let a network be tested without a browser. PRD-v2 §15 adopts "Chromium with an open-source automation layer". A tab must never go where its network doesn't live, whatever a request names (R6-11). Names and rules: architecture-fleet §16.2, §16.4, §16.5 and §16.8.

## Change
1. **Check current documentation** for chromedp and go-rod (licence, upkeep, arm64, connecting to a remote browser, and setting the Host header that Chromium accepts), and for driving the protocol directly over `golang.org/x/net/websocket`, which is already a dependency. Choose the simplest that meets this task. Justify any new module in the PR, and add it with `go get`.
2. **Package `fleet/browser`** with the names in §16.8: `Page`, `Node`, `Dialer`, `NewDialer`, `Network`, `StopError`, `ErrNotSent`, `ErrNotFound` and `ErrHostRefused`.
   - `NewDialer` connects to `browser-<env>:9222` as CO-110 documents.
   - Each `Open` creates a fresh tab, and `closeTab` closes it.
   - Every call has a time limit **(proposal:** 30 seconds for `Go`, 10 seconds for the rest).
3. **Hosts:** `Go` refuses an address whose host isn't one of the tab's hosts, and refuses again when redirects end on another host (`ErrHostRefused`). Images, scripts and other sub-resources load normally.
4. **Package `fleet/browser/browsertest`:** a `Dialer` and a `Page` over saved HTML, keyed by address.
   - They support the selector subset documented in the package comment: tag, `#id`, `.class`, `[attr]`, `[attr=value]`, and descendant.
   - They record every `Open`, `Go`, `Click` and `Type` for tests to check, and can be told to fail a call.
   - HTML is parsed with `golang.org/x/net/html`, which is already a dependency.
5. Nothing logs page text, typed text, or an address with its query.

## Interfaces
- **Consumes:** `fleetclient.Act`, `fleetclient.Read` and `fleetclient.ReadItem` (CO-112); CO-110's start contract (port `9222`, the Host rule).
- **Produces:** `browser.Page`, `browser.Node`, `browser.Dialer`, `browser.NewDialer`, `browser.Network`, `browser.StopError`, `browser.ErrNotSent`, `browser.ErrNotFound`, `browser.ErrHostRefused`; `browsertest.NewDialer` and its recorded calls.

## Constraints
- Unit tests use `browsertest`. A test that needs Chromium sits behind the build tag `chromium` and skips when no browser is present; it never loads a real site.
- No detection evasion of any kind (PRD-v2 §3).
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestGoRefusesAHostOffTheList`
- [ ] `TestRedirectOffTheListIsRefused`
- [ ] `TestEveryOpenIsAFreshTabAndIsClosed`
- [ ] `TestBrowsertestFindsClicksAndTypesBySelector`
- [ ] `TestCDPPageAgainstChromium` (tag `chromium`): load a local `httptest` page in CO-110's image, then find, click and type; the output is pasted in the PR.
- [ ] `make verify` is green.

## References
PRD-v2 §3 and §15 · architecture-fleet §16.2, §16.5 and §16.8
