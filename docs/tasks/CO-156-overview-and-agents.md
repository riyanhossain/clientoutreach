---
id: CO-156
title: Overview, Needs you and Agents
milestone: R8
wave: 50
priority: P0
size: L
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-155]
owns: [internal/api/overview*.go, internal/api/agents*.go, internal/api/needs*.go, web/src/routes/overview/**, web/src/routes/agents/**, web/src/routes/needs/**, web/src/routes/agent-overview/**, internal/api/server.go, cmd/outreach/serve.go, internal/fleet/agents.go, internal/fleet/agents_test.go, cmd/outreach/serve_test.go]
---

## Context
R8 rebuilds every screen as React over a JSON API ([architecture-web.md](../architecture-web.md) §9, §10, §15). This task is one **slice**: the API routes and the screens for one area, in one PR. Since CO-155 the old `html/template` screens are no longer served, but their handlers in `internal/web` (and, for install-wide screens, `internal/fleet/web` in git history before CO-154) are the reference: **every fact and every action the old screen offers must survive**, renamed from "bot" to "agent".

## Target
The install-wide Overview (mocked: `design/web/fleet.html`), Needs you, the Agents list with create, rename, pause, resume and delete, one agent's own Overview, and the agent switcher's data.

## Change
1. **Install-wide routes:**
   - `GET /api/overview`: the KPIs (waiting on you, emails sent today of today's caps, replies today, model spend today of the daily budgets), one row per agent (name, goal, state, emails today of its cap, leads ready, spend of budget, needs-you count), emails sent per day over 14 days across agents, the five most urgent needs-you items, and the service's memory and processor from the sampler (its latest `outreach` sample in the last 5 minutes, null when none). Totals are sums of the rows.
   - `GET /api/needs`: every waiting item across agents, most urgent first (replies asking for a call, stopped browsers, replies, spot checks, sequences, posts, strategies), as today's `/needs-you`.
   - The API reaches the host's `Create`, `Pause`, `Resume` and `Delete` through one field on `api.Deps`, `Host Lifecycle` (a small interface defined in `internal/api/agents.go`), set in `cmd/outreach/serve.go`. A rename uses `fleet.Store.RenameAgent` (new; records no event).
   - `GET /api/agents` (for the switcher and the list) answers `{"agents": [{"id", "name", ...}]}`, oldest first; the shell's switcher (CO-152) reads `agents[].id` and `agents[].name`, `POST /api/agents` `{name, goal}` → 201 with the new agent (through `host.Create`; the full first-run wizard is CO-168), `PATCH /api/agents/{id}` `{name}`, `POST /api/agents/{id}/pause` and `/resume`, `POST /api/pause-all` and `/api/resume-all`, `DELETE /api/agents/{id}` with `{confirm_name}` that must equal the name (422 otherwise).
2. **One agent's Overview:** `GET /api/agents/{id}/overview`, everything today's `/` shows for a bot (pipeline, sequences in flight with their strips, today's work, replies, spend, R7's suggestions count).
3. **Screens:** Overview as mocked; Needs you; Agents with a delete dialog that asks for the name typed; one agent's Overview; the sidebar's agent switcher reads `GET /api/agents`. Counts come from the agents in-process (the registry reads counts only, R8-1).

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
- [ ] `TestOverviewTotalsAreSumsOfAgents`, `TestNeedsYouMostUrgentFirst`.
- [ ] `TestCreateAgentReturnsANewID` (with CO-154's removal of the e2e `TestCreateBotAndPauseAll` and `TestFleetScreenMatchesInstanceSummaries`, these and the overview totals carry that coverage), `TestDeleteNeedsTheExactName`, `TestPauseKeepsTheAgentReadable`, `TestPauseAllPausesEveryAgent`.
- [ ] A cross-agent test for every agent route (`internal/api` helper from CO-153).
- [ ] Vitest tests for any screen logic that is easy to get wrong (grouping, totals, formatting).
- [ ] Screenshots in the PR of every screen at 1440 px (light and dark) and 390 px (light), with the sample data the tests use.
- [ ] `make verify` is green.

## References
architecture-web.md §9, §10, §15 · design/web/ · design/out/
