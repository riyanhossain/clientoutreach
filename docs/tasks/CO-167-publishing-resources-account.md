---
id: CO-167
title: Publishing, Resources and account settings
milestone: R8
wave: 50
priority: P0
size: M
area: webapp
difficulty: D2
profile: copilot-auto
reviewers: []
depends_on: [CO-155]
owns: [internal/api/publishing*.go, internal/api/resources*.go, internal/api/account*.go, web/src/routes/publishing/**, web/src/routes/resources/**, web/src/routes/account/**, internal/api/server.go, cmd/outreach/serve.go]
---

## Context
R8 rebuilds every screen as React over a JSON API ([architecture-web.md](../architecture-web.md) §9, §10, §15). This task is one **slice**: the API routes and the screens for one area, in one PR. Since CO-155 the old `html/template` screens are no longer served, but their handlers in `internal/web` (and, for install-wide screens, `internal/fleet/web` in git history before CO-154) are the reference: **every fact and every action the old screen offers must survive**, renamed from "bot" to "agent".

## Target
The install-wide Publishing switch and networks, Resources, and the owner's account settings.

## Change
1. **Routes:** the publishing switch is reached through one `api.Deps` field, `Publishing` (an interface satisfied by the fleet app, set in `serve.go`). `GET /api/publishing`, `POST /api/publishing/on`, `/off`, `POST /api/publishing/networks/{network}` (as today's fleet routes; `GET /api/publishing/open` is CO-160's); `GET /api/resources` (the service's memory and processor, each browser and Postiz container from the sampler, read through `Deps.Registry.Samples` as the Overview does, and per agent its model spend, tokens and jobs run, §6.4); the account screen uses CO-151's `POST /api/auth/password` and sign-out.
2. **Screens:** Publishing and Resources as in `design/out/fleet-publishing.html` and the old Resources screen, in the R8 look; Account with the email shown, a password change, and Sign out.

## Interfaces
- **Consumes:** `api.New`, the helpers and `apitest` (CO-153); `app.Services`; `host.Host` (CO-155); the shell, client and shared components (CO-152).
- **Produces:** the routes above.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- **Handlers stay thin** (§9): parse, call the agent's package through `app.Services`, write JSON with the `internal/api` helpers (CO-153). No SQL in `internal/api` beyond what the old handler already ran read-only.
- **Agent routes** are `/api/agents/{id}/...` and go through the agent resolver; install-wide routes read the registry. Every agent route has a cross-agent test: agent B's ID never returns agent A's data (R8-1).
- **Shared registry files, append-only:** `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`. A new shadcn/ui component may be added under `web/src/components/ui/`; never edit an existing one there. Ask before adding an npm dependency.
- **Look:** the R8 shell and tokens (CO-152) and the mockups in `design/web/` where the screen is mocked; for content, the old design in `design/out/<screen>.html`. Every number in tabular figures; colour only on data and status; one primary button per screen.

## Ownership
May edit the paths in `owns`, and append to `internal/api/routes.go`, `web/src/routes.tsx` and `web/src/nav.ts`. Ask before touching anything else.

## Acceptance
- [ ] `TestResourcesPerAgentFromSpendNotContainers`, `TestPublishingOnOffAsToday`.
- [ ] A cross-agent test for every agent route (`internal/api` helper from CO-153).
- [ ] Vitest tests for any screen logic that is easy to get wrong (grouping, totals, formatting).
- [ ] Screenshots in the PR of every screen at 1440 px (light and dark) and 390 px (light), with the sample data the tests use.
- [ ] `make verify` is green.

## References
architecture-web.md §9, §10, §15 · design/web/ · design/out/
