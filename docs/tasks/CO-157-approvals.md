---
id: CO-157
title: Approvals
milestone: R8
wave: 50
priority: P0
size: L
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-155]
owns: [internal/api/approvals*.go, internal/api/messages*.go, web/src/routes/approvals/**]
---

## Context
R8 rebuilds every screen as React over a JSON API ([architecture-web.md](../architecture-web.md) §9, §10, §15). This task is one **slice**: the API routes and the screens for one area, in one PR. Since CO-155 the old `html/template` screens are no longer served, but their handlers in `internal/web` (and, for install-wide screens, `internal/fleet/web` in git history before CO-154) are the reference: **every fact and every action the old screen offers must survive**, renamed from "bot" to "agent".

## Target
One agent's Approvals screen (mocked: `design/web/approvals.html`): sequences, replies, spot checks and social items.

## Change
1. **Routes:** `GET /api/agents/{id}/approvals?kind=all|sequence|reply|spot|social` (the queue, grouped as today, with the oldest wait), `GET /api/agents/{id}/approvals/{aid}` (the item: its emails as they will be sent, the opt-out line, the campaign and angle, the planned days, why the lead qualified, the site findings and the evidence quotes), `POST .../approvals/{aid}/approve`, `/reject`, `/snooze`, and `POST /api/agents/{id}/messages/{mid}` (edit one step's text, as today's `/messages/{id}/edit`).
2. **Screen** as mocked: the queue on the left with replies first, the selected item on the right, the emails as tabs, the evidence beside them. Phrases are highlighted as facts **only where the stored draft records which quote or finding backs them**; if nothing records that today, show the quotes beside the draft without highlights and say so in the PR (a follow-up, not new drafting work).
3. Approving still goes through `approval.Service` and the safety guard exactly as today; replies always wait for the owner; a trusted campaign's spot checks look as today.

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
- [ ] `TestApproveGoesThroughTheApprovalService`, `TestRejectAndSnoozeAsToday`, `TestEditStepChangesOnlyThatStep`.
- [ ] `TestQueueGroupsRepliesFirstWithOldestWait`.
- [ ] A cross-agent test for every agent route (`internal/api` helper from CO-153).
- [ ] Vitest tests for any screen logic that is easy to get wrong (grouping, totals, formatting).
- [ ] Screenshots in the PR of every screen at 1440 px (light and dark) and 390 px (light), with the sample data the tests use.
- [ ] `make verify` is green.

## References
architecture-web.md §9, §10, §15 · design/web/ · design/out/
