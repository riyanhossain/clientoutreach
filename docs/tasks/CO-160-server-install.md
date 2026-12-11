---
id: CO-160
title: Server install and Postiz access
milestone: R8
wave: 50
priority: P0
size: L
area: deploy
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-155]
owns: [docker-compose.yml, install.sh, deploy/caddy/**, docs/guide/**, docs/runbooks/**, scripts/fleet/open.sh, internal/api/handoff*.go, internal/api/postiz*.go, internal/api/server.go, cmd/outreach/serve.go, deploy/compose_test.go, deploy/install_test.go, internal/api/server_test.go]
---

## Context
R8 runs on the owner's computer or on a server ([architecture-web.md](../architecture-web.md) §8, decision 2). A plain server gets Caddy; a server that already runs a reverse proxy (the owner's VPS runs Dokploy with Traefik) uses that proxy. Postiz needs its own host name for its cookies (R5-7) and must reach only the signed-in owner. Since CO-154 removed `internal/fleet/web`, Postiz's port and hand-off on a computer are gone too; this task brings them back on the session.

## Target
Compose, the install script, the Caddy configuration, the guide and runbooks, and Postiz access.

## Change
1. **Caddy** under the Compose profile `server`, with `deploy/caddy/Caddyfile` built from the environment: the app's domain → `outreach:7878`; the Postiz domain → `outreach:7809`, which checks the host and the session itself (step 3). There is no `forward_auth`.
2. **`sh install.sh --domain <name> [--postiz-domain <name>]`** writes `OUTREACH_PUBLIC_URL=https://<name>` (and the Postiz domain, defaulting to `<first label>-postiz.<rest>`) to `.env`, sets Postiz's `FRONTEND_URL`/`MAIN_URL`/`NEXT_PUBLIC_BACKEND_URL` to it, and starts the `server` profile. Without `--domain` nothing changes for a computer.
3. **Postiz access through `outreach`:**
   - On a computer, `outreach` also listens on `127.0.0.1:7809` and passes requests to Postiz when the request's `localhost` session (CO-151's `IssueSession`) is valid.
   - The hand-off route `GET /api/publishing/open` (gated) issues a session for the Postiz host and redirects to `<postiz host>/__outreach/handoff?token=…`, which `outreach` answers by setting that host's cookie and redirecting to Postiz. The token is single-use and lives 60 seconds.
4. **Behind an existing proxy:** the guide gets a Dokploy section. Deploy the repository's Compose file as a Compose app without the `server` profile, and set `OUTREACH_PUBLIC_URL` and `OUTREACH_POSTIZ_PUBLIC_URL`. In the Domains tab, route the app's domain to `outreach:7878` and the Postiz domain to `outreach:7809`, with no labels and no fork. The DNS records are "DNS only" so the proxy can issue certificates. For any other proxy, one sentence: route the Postiz domain to `outreach:7809`.
5. **The guide** (`docs/guide/install.md`) is rewritten for R8: one line, the setup link, the sign-in, agents instead of bots, a server with `--domain`, and Dokploy. The runbooks rename bots to agents and drop slot numbers and the owner key.

## Interfaces
- **Consumes:** `auth.Service.IssueSession`, `Session`, `/api/auth/check` (CO-151); `api` helpers (CO-153); `serve`'s listeners (CO-155).
- **Produces:** the `server` profile, `install.sh --domain`, `GET /api/publishing/open`, `/__outreach/handoff`, the 7809 listener.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- Nothing is deployed to any real server in this task: proof is local. The deployment to the owner's VPS happens at the exit, with the owner's go-ahead.
- Postiz's open sign-up reaches only the signed-in owner, on a computer and on a server (R5 rules hold).

## Ownership
May edit the paths in `owns`. Ask before touching anything else.

## Acceptance
- [ ] `docker compose config` is valid with and without `--profile server`.
- [ ] `TestHandoffTokenSingleUseFor60Seconds` (with the next two, replaces the e2e `TestPublisherPortKeepsTheOwnerKey` removed by CO-154), `TestPostizListenerNeedsLocalhostSession`, `TestHandoffSetsCookieOnlyForPostizHost`.
- [ ] A local run with `--domain outreach.localhost` (Caddy's internal certificate) shows the setup page and signs in over HTTPS; screenshots in the PR.
- [ ] The guide's Dokploy section is reviewed against Dokploy's and Traefik's current documentation (links in the PR).
- [ ] `make verify` is green.

## References
architecture-web.md §8 · architecture-fleet.md §15 (R5-6, R5-7)
