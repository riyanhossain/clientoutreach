---
id: CO-104
title: The fleet's Publishing screen and the publisher's port
milestone: R5
wave: 33
priority: P0
size: L
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-093, CO-102]
owns: [internal/fleet/web/publish*.go, internal/fleet/web/templates/publishing.html, internal/fleet/web/templates/base.html, internal/fleet/web/server.go]
---

## Context
The owner turns publishing on, sets up Mastodon and LinkedIn, and opens Postiz's own screens to connect accounts, all from the fleet (PRD-v2 §11.1 and §12.2). A browser sends a host's cookies to every port of that host, so Postiz must never answer the browser directly: it would collect the owner key that opens every screen (architecture-fleet §3, CO-044). Port 7809 is therefore the fleet's, behind `web.Gate`, and the fleet passes requests on to Postiz without the owner cookie (invariant R5-7). Names and rules: architecture-fleet §15.6.

## Target
The fleet's `GET /publishing` screen and its actions, as in `design/out/fleet-publishing.html`, and port 7809 in the fleet's port routing.

## Change
1. **The screen:**
   - `GET /publishing`, `POST /publishing/on`, `POST /publishing/off` and `POST /publishing/networks/{network}`, through `App.Publisher()`;
   - register the routes in `internal/fleet/web/server.go`, and add a "Publishing" entry to the fleet's navigation in `templates/base.html`;
   - client IDs and secrets are write-only fields: "Set on …" and Replace;
   - "Open the publisher" links to `http://127.0.0.1:7809/`.
   - When publishing isn't installed, the screen says so in plain words.
2. **Port 7809** in the fleet's routing by port:
   - every request passes `web.Gate` with the fleet's key, and the existing refusal of bot addresses;
   - it is passed on to `UIURL()`, keeping the browser's `Host` and `Origin`, which match Postiz's `FRONTEND_URL`;
   - the `outreach_owner` cookie is removed from what is passed on, and every other cookie kept;
   - a `Set-Cookie` named `outreach_owner` from Postiz is dropped;
   - WebSocket upgrades are passed through if Postiz uses them.
   - When publishing is off or Postiz doesn't answer, the fleet shows "Publishing is off. Turn it on from the fleet."
3. **Network sign-in callbacks.** Mastodon and LinkedIn return to Postiz through a cross-site redirect, which the `SameSite=Strict` owner cookie doesn't follow.
   - Check Postiz's callback (CO-094's facts) and make it reach Postiz for the owner in the smallest way, for example a same-site page that continues once.
   - Don't let anyone without the key reach Postiz.
   - **Ask the coordinator before exempting any path from `web.Gate`.**

## Interfaces
- **Consumes:**
  - `publish.Service` (`State`, `On`, `Off`, `SetNetwork`, `UIURL`) and `(*fleet/app.App).Publisher` (CO-102);
  - `web.Gate`, `web.OwnerCookie`, `fleet/app.IsBotAddr` and the fleet's port routing (existing);
  - the design (CO-093).
- **Produces:** `fleet/web.App.Publisher()` (the interface gains it), the routes above, and port 7809's handling.

## Constraints
- The owner key never reaches Postiz, a page, a log or a URL (invariant 14, R5-7).
- No handler decides on its own who may see it; `web.Gate` decides (invariant 14).
- Plain words; no container names, file paths or variable names on screen.
- Never contact a real person or a live account; tests use an `httptest` stand-in for Postiz's screens and a fake Docker.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPublisherPortNeedsTheOwnerKey`
- [ ] `TestOwnerCookieNeverReachesPostiz` (Postiz's own cookies pass both ways)
- [ ] `TestBotAddressRefusedOnPublisherPort`
- [ ] `TestNetworkSignInCallbackReachesPostizForTheOwner`
- [ ] `TestPublishingOffPage`
- [ ] `TestTurnOnAndOffButtons`
- [ ] `TestNetworkSecretFieldsAreWriteOnly`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §11.1, §12.2 and §12.4 · architecture-fleet §3, §10 (invariants 13 and 14) and §15.6
