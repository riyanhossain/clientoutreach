---
id: CO-143
title: The browser's automation port needs its key (micro-task)
milestone: R6
wave: 38
priority: P0
size: S
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-110, CO-115, CO-116]
owns: [deploy/browser/**, internal/fleet/browser/*.go]
---

## Context
CO-115 (#377) found this in a live check on OrbStack. OrbStack doesn't isolate Docker's bridge networks from each other (orbstack/orbstack#1944). A bot can't resolve `browser-N` by name, but it can reach it by IP. The view on 6080 refuses it, because it needs the browser's key. But `deploy/browser/start.sh` relays the automation endpoint on 9222 with plain `socat`, so a bot gets Chrome DevTools Protocol 200 by IP. With it, a compromised bot could drive a signed-in browser directly, bypassing the fleet's turns, caps, guard and challenge stops. That breaks invariant 11 (bots are strangers) and R6-1.

The fix gives 9222 the same key 6080 already needs. It runs on Claude because it's a security boundary. It merges before CO-121, which builds the fleet's runner on the dialer. Names: architecture-fleet §16.2 and §16.8.

## Target
`deploy/browser/` (the relay, its tests and README), and the dialer in `internal/fleet/browser`.

## Change
1. **The automation endpoint needs the browser's key.**
   - Replace the plain `socat` relay on each non-loopback address's 9222 with a small header-checking proxy in the image, in the same style as `view_auth.py`.
   - Before relaying a connection to `127.0.0.1:9222`, it reads that connection's first request head and requires exactly one `X-Outreach-View-Key` equal to `OUTREACH_VIEW_KEY`, compared in constant time.
   - It removes that header, then splices bytes both ways. This covers both the HTTP `/json/*` calls and the WebSocket upgrade.
   - Anything else gets `403` and is closed, and nothing reaches Chromium.
   - Chromium's own Host and Origin checks stay as they are (never `--remote-allow-origins=*`).
2. **The fleet sends the key.** `NewDialer(hc *http.Client, key func(env int) string) Dialer`: every HTTP request and every WebSocket handshake to `browser-<env>:9222` carries `X-Outreach-View-Key: key(env)`. The fleet already holds the five keys (`fleetweb.Keys.Browsers`), and CO-121 passes them in.
3. **The key never appears in a log, an error or an action.**

## Interfaces
- **Consumes:** `OUTREACH_VIEW_KEY` (CO-110), `fleetweb.Keys.Browsers`, and CO-116's `Dialer`.
- **Produces:** `NewDialer(hc, key)`, recorded in architecture-fleet §16.8. CO-121 uses this signature.

## Constraints
- Invariants 11 and 13, and R6-1: nothing is published, and a page in the browser still can't drive it.
- Pure stdlib in the image's proxy, plus what the image already ships. No new package.
- Never contact a real person or a live account; tests use in-process fakes and the image's own test run.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestAutomationPortRefusesWithoutKey` (no header, a wrong key, or two keys gets 403 for both an HTTP `/json/version` and a WebSocket upgrade, and nothing reaches the upstream)
- [ ] `TestAutomationPortRelaysWithKey` (the right key reaches the upstream with the header removed)
- [ ] `TestDialerSendsTheBrowserKey` (HTTP and WebSocket)
- [ ] Live evidence in the PR, on the PM's machine: `bot-1` to `browser-1:9222` by IP is refused, and the fleet still drives `browser-1`.
- [ ] `make verify` is green.

## References
architecture-fleet §16.2 and §16.8 · invariants 11 and 13 · R6-1 · CO-110, CO-115, CO-116, CO-121
