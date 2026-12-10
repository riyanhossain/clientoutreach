---
id: CO-161
title: Campaigns, a campaign and campaigns compared
milestone: R8
wave: 50
priority: P0
size: M
area: webapp
difficulty: D2
profile: copilot-auto
reviewers: []
depends_on: [CO-155]
owns: [internal/api/campaigns*.go, web/src/routes/campaigns/**]
---

## Context
R8 rebuilds every screen as React over a JSON API ([architecture-web.md](../architecture-web.md) §9, §10, §15). This task is one **slice**: the API routes and the screens for one area, in one PR. Since CO-155 the old `html/template` screens are no longer served, but their handlers in `internal/web` (and, for install-wide screens, `internal/fleet/web` in git history before CO-154) are the reference: **every fact and every action the old screen offers must survive**, renamed from "bot" to "agent".

## Target
One agent's Campaigns list, campaigns compared (R7), and one campaign with its sequence setup and trust panel.

## Change
1. **Routes:** `GET /api/agents/{id}/campaigns` (the list and the side-by-side comparison of R7, with counts, rates and their ranges), `POST .../campaigns` (create, as today), `GET .../campaigns/{cid}` (setup, steps, angles, the trust level and its spot-check numbers), `PATCH .../campaigns/{cid}` (what today's `POST /campaigns/{id}` saves).
2. **Screens:** Campaigns with the comparison; a campaign (review all and trusted states as in `design/out/campaign.html` and `campaign-trusted.html`).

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
- [ ] `TestCampaignsCompareShowsRangesAsToday`, `TestSaveCampaignAsToday`, `TestTrustOnlyAsToday` (no new way to raise trust).
- [ ] A cross-agent test for every agent route (`internal/api` helper from CO-153).
- [ ] Vitest tests for any screen logic that is easy to get wrong (grouping, totals, formatting).
- [ ] Screenshots in the PR of every screen at 1440 px (light and dark) and 390 px (light), with the sample data the tests use.
- [ ] `make verify` is green.

## References
architecture-web.md §9, §10, §15 · design/web/ · design/out/
