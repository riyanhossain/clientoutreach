---
id: CO-108
title: The publisher on its own host name, so bot pages can't read its cookies
milestone: R5
wave: 33
priority: P0
size: M
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-104]
owns: [docker-compose.yml, deploy/**, internal/fleet/web/server.go, internal/fleet/web/publish*.go, internal/fleet/web/handoff*.go, internal/fleet/web/templates/publishing.html, internal/fleet/publish/mastodon*.go, docs/runbooks/social-publishing.md]
---

## Context
CO-104's security review (#359) found this. Postiz sets its sign-in cookies (`auth`, `showorg`) on host `127.0.0.1` without `HttpOnly`: under `NOT_SECURED` its own frontend reads them from `document.cookie` (CO-094 F3). Cookies ignore ports, so script on a bot's dashboard (`127.0.0.1:7801`–`7805`, content the bot serves) can read or overwrite the owner's Postiz session. A bot reaches `postiz:5000` on its own `bot-N-net`, so a stolen session opens every workspace and its key. That breaks invariant 11 (bots are strangers) and R5-6 (each bot holds only its own key).

The fix gives the publisher its own host name. Browsers keep cookies per host, so pages on `127.0.0.1` can never see cookies set on `localhost`. R5 doesn't close until this merges. Names and rules: architecture-fleet §15.1, §15.6 and §15.7.

## Target
The Compose stack, the fleet's port and host routing, a one-time handoff for the second host, the Mastodon and LinkedIn return addresses, and the runbook.

## Change
1. **Postiz's own addresses** become `http://localhost:7809` (`MAIN_URL`, `FRONTEND_URL`) and `http://localhost:7809/api` (`NEXT_PUBLIC_BACKEND_URL`), in `docker-compose.yml` and its deploy tests.
2. **Host per port, in the fleet** (`internal/fleet/web`, not in `web.Gate`, whose loopback rule stays as it is):
   - port 7809 answers only `Host: localhost:7809`;
   - every other fleet port (7878 and 7801–7805) refuses any `localhost` host, so no bot page is ever served on host `localhost`;
   - a wrong host gets 403 with a plain message, and nothing is proxied.
3. **A one-time handoff for the second host.** The owner key's cookie on `127.0.0.1` isn't sent to `localhost`, and the key must never appear in a page or a URL (AGENTS rule 6).
   - "Open the publisher" on the fleet's Publishing screen becomes `POST /publishing/open`, behind `web.Gate` and the origin check. It mints a random one-time token, kept in memory only, valid for 60 seconds and used once.
   - It answers 303 to `http://localhost:7809/owner-handoff?t=<token>`.
   - On 7809, `GET /owner-handoff` consumes the token. A valid token sets `web.OwnerCookie` with the fleet's key for host `localhost` (`HttpOnly`, `SameSite=Strict`, `Path=/`, the same lifetime as today), then answers 200 with the fixed continue page that the OAuth bounce uses (target `/`, a meta refresh plus a Continue link, with the same headers). A 303 would fail: after a cross-site start, browsers don't send a Strict cookie on the redirected request. The reload starts on `localhost:7809` itself, so it carries the cookie, and `no-referrer` keeps the token out of Postiz's `Referer` (PM, 2026-12-01, CO-108's `ask`).
   - An unknown, used or expired token gets 403 and sets nothing.
   - The token never reaches Postiz, a log or an action.
4. **Network returns:**
   - the Mastodon app's `redirect_uri` becomes `http://localhost:7809/integrations/social/mastodon` (`fleet/publish`);
   - the runbook gives LinkedIn's return address as `http://localhost:7809/integrations/social/linkedin`;
   - the OAuth return bounce (§15.6, #358) applies on `localhost:7809` exactly as it did on `127.0.0.1:7809`.
5. **The runbook** uses `localhost:7809` everywhere the publisher appears, and says to open it from the fleet's Publishing screen.
6. **IPv6.** Check how browsers resolve `localhost` while Compose publishes `127.0.0.1:7809` only. If a supported browser fails to fall back from `::1`, say so in the PR before changing the binding.

## Interfaces
- **Consumes:** `web.Gate`, `web.OwnerCookie`, CO-104's publisher proxy and Publishing screen, CO-102's Mastodon registration.
- **Produces:** routes `POST /publishing/open` (fleet, 7878) and `GET /owner-handoff` (7809), and the host rule per port (architecture-fleet §15.6).

## Constraints
- The owner key never appears in a page, a URL, a log or an error; the handoff carries only the one-time token.
- Invariants 11, 13 and 14, and R5-6 and R5-7, hold: Postiz still publishes no port, and the owner cookie never reaches Postiz.
- Never contact a real person or a live account; tests use in-process fakes (`httptest`, the fake Postiz).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPublisherAnswersOnlyOnLocalhost`
- [ ] `TestBotPortsRefuseLocalhost`
- [ ] `TestHandoffTokenSetsTheCookieOnceThenExpires` (used once, refused after 60 s, refused when unknown)
- [ ] `TestOpenThePublisherNeedsTheKeyAndAPost`
- [ ] `TestMastodonRedirectURIUsesLocalhost`
- [ ] `TestOAuthReturnBounceOnLocalhost`
- [ ] `make verify` is green.

## References
architecture-fleet §15.1, §15.6 and §15.7 · invariants 11, 13 and 14 · R5-6, R5-7 · CO-094 F3, CO-097, CO-102, CO-104
