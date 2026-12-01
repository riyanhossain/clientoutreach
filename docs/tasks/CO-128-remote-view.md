---
id: CO-128
title: The remote view, behind the owner key
milestone: R6
wave: 40
priority: P0
size: M
area: security
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-113, CO-115, CO-121, CO-125]
owns: [internal/fleet/web/view*.go, internal/fleet/web/server.go, internal/fleet/web/templates/view.html, internal/web/origin.go, internal/web/origin_test.go, internal/fleet/app/environments.go, internal/fleet/app/view_test.go]
---

## Context
The owner signs in to each network by hand, through a remote view of the environment's browser inside the dashboard (PRD-v2 §11.3). The bot never sees or stores a password (R6-8). The view carries a signed-in session and the owner's keystrokes, so it is the owner's alone (R6-9). It sits behind the owner key on the fleet's own port, as CO-044 does for every screen, and no container can reach it. Cookies are shared by every port of a host, so the owner key must never reach a browser container, and the browser's view key must never reach the owner's browser. Names and rules: architecture-fleet §3, §10 and §16.6.

## Change
1. **Routes:**
   - `GET /environments/{slot}/view` is a page in the fleet's frame, as in `environment-view.html`.
   - `GET /environments/{slot}/view/{path...}` passes the view's assets and websocket to `browser-N:6080`.
   - The pass-through drops `Cookie`, adds the browser's view key in the header CO-110 chose, and drops `Set-Cookie`.
   - A browser that doesn't answer shows "This browser is stopped." in plain words.
2. **`web.Gate`** treats a websocket upgrade as a change: same origin only. This holds for every service, so there is still one gate (invariant 14).
3. **The owner's hold:** the websocket takes `OpenView`'s hold when it opens and releases it when it closes, so bots wait meanwhile (R6-2).
4. **Nothing of the stream** is logged, stored or inspected. `view.opened` and `view.closed` carry the environment slot only.

## Interfaces
- **Consumes:** `(*fleetapp.App).OpenView` (CO-121); `fleetweb.Keys.Browsers` and the refusal of bot and browser addresses (CO-115); the view-key header (CO-110); the environment screens' "Sign in" link (CO-125); `web.Gate`; `httputil.ReverseProxy`.
- **Produces:** the remote view routes, and `web.Gate`'s same-origin rule for websockets.

## Constraints
- The view key never appears in a page, a log, an error or the owner's browser. The owner key never reaches a browser container.
- Never framed (`X-Frame-Options: DENY` stays).
- Every existing gate and fleet screen test passes unchanged.
- Never sign in to a real account. Evidence uses local test pages only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestViewNeedsTheOwnerKey`
- [ ] `TestCrossOriginWebsocketIsRefused`, on the fleet and on a bot's dashboard.
- [ ] `TestOwnerKeyNeverReachesTheBrowser`
- [ ] `TestViewKeyNeverReachesTheOwnersBrowser`: page, headers and redirects.
- [ ] `TestBotsWaitWhileTheViewIsOpen`, `TestClosingTheViewReleasesTheEnvironment`
- [ ] `TestViewIsNeverFramed`
- [ ] Evidence on the worker machine: with `browser-1` running a local test page, the view opens through the fleet in Chrome and Safari; from `bot-1` and from `browser-1` it is refused.
- [ ] `make verify` is green.

## References
PRD-v2 §11.3 and §12.4 · architecture-fleet §3, §10 (invariants 11, 13 and 14) and §16.6
