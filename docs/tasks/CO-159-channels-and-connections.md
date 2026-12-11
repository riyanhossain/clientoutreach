---
id: CO-159
title: Channels and connections, secrets write-only
milestone: R8
wave: 50
priority: P0
size: L
area: webapp
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-155]
owns: [internal/api/channels*.go, internal/api/connections*.go, web/src/routes/channels/**, web/src/routes/connections/**]
---

## Context
R8 rebuilds every screen as React over a JSON API ([architecture-web.md](../architecture-web.md) §9, §10, §15). This task is one **slice**: the API routes and the screens for one area, in one PR. Since CO-155 the old `html/template` screens are no longer served, but their handlers in `internal/web` (and, for install-wide screens, `internal/fleet/web` in git history before CO-154) are the reference: **every fact and every action the old screen offers must survive**, renamed from "bot" to "agent".

## Target
One agent's Channels screen and its connections: mailboxes, the mail server and its domains, the model provider, and publishing keys.

## Change
1. **Routes:** `GET /api/agents/{id}/channels`, `POST .../channels/{name}/resume`, `POST .../channels/email/test`, `POST .../channels/unresolved/{uid}/sent` and `/not-sent`; `GET .../connections` (every secret only as `SecretState`), `POST .../connections/model` and `/model/test`, `POST .../connections/mailboxes`, `.../mailboxes/{mid}/test`, `/remove`, `/resume`, `POST .../connections/server`, `.../domains/{d}/check`, `/test`, `/arrived`, `POST .../connections/publishing` and `/publishing/test` — each what today's form route does.
2. **Resume for a network that two channels share.**
   - The Postiz `linkedin` network and the LinkedIn browser channel share one channel name, so they share one guard channel state (architecture-fleet: a channel's `Name()` is the network).
   - Today, Resume for `linkedin` goes only to the browser channel, which needs an environment and a live account. So an agent that posts to LinkedIn only through Postiz can never be resumed. CO-155 found this.
   - The fix: when the agent has no browser environment for the network, `POST .../channels/{name}/resume` resumes the guard's channel state directly, as it does for the other Postiz networks.
   - Browser actions still check their own account state, so this never lets a challenged browser account act.
   - Test: `TestResumePostizLinkedInWithoutABrowser`.
3. **A test with an empty secret field uses the kept secret only for its saved destination** (architecture-fleet §8.1): through the channel package's `Kept…`/`ProbeKept` functions. The API never calls `secrets.Store.Get` and never sees a kept value.
4. **Screens:** Channels; Connections with write-only secret fields ("Key saved · added 11:38 · Replace"), each test's result in words.

## Interfaces
- **Consumes:** `api.New`, the helpers and `apitest` (CO-153); `app.Services`; `host.Host` (CO-155); the shell, client and shared components (CO-152).
- **Produces:** the routes above; CO-168's first run reuses the model and mailbox routes.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- **Handlers stay thin** (§9): parse, call the agent's package through `app.Services`, write JSON with the `internal/api` helpers (CO-153). No SQL in `internal/api` beyond what the old handler already ran read-only.
- **Agent routes** are `/api/agents/{id}/...` and go through the agent resolver; install-wide routes read the registry. Every agent route has a cross-agent test: agent B's ID never returns agent A's data (R8-1).
- **Shared registry files, append-only:** `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`. A new shadcn/ui component may be added under `web/src/components/ui/`; never edit an existing one there. Ask before adding an npm dependency.
- **Look:** the R8 shell and tokens (CO-152) and the mockups in `design/web/` where the screen is mocked; for content, the old design in `design/out/<screen>.html`. Every number in tabular figures; colour only on data and status; one primary button per screen.
- R8-5 and architecture-fleet §8.1 are this task's review focus.

## Ownership
May edit the paths in `owns`, and append to `internal/api/routes.go`, `web/src/routes.tsx` and `web/src/nav.ts`. Ask before touching anything else.

## Acceptance
- [ ] `TestConnectionsNeverReturnASecret` (stored key, password and token values never appear in any response body of this slice).
- [ ] `TestEmptyKeyTestUsesKeptKeyOnlyForSavedProvider`, `TestMailboxTestBindsKeptPasswordToSavedServer`.
- [ ] `TestResumePostizLinkedInWithoutABrowser` (and resuming a browser LinkedIn account that isn't live still refuses).
- [ ] `TestApiNeverReadsSecretsStore`: it type-checks every non-test file in `internal/api` with the standard library and fails on any call to `(*secrets.Store).Get`. `Services.Secrets` is the concrete store, whose `Has` calls `Get`, so a fake store can't be put under the handlers. The PR shows the test failing on a temporary call.
- [ ] A cross-agent test for every agent route (`internal/api` helper from CO-153).
- [ ] Vitest tests for any screen logic that is easy to get wrong (grouping, totals, formatting).
- [ ] Screenshots in the PR of every screen at 1440 px (light and dark) and 390 px (light), with the sample data the tests use.
- [ ] `make verify` is green.

## References
architecture-web.md §9, §10, §15 · design/web/ · design/out/
