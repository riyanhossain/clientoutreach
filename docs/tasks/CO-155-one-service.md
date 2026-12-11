---
id: CO-155
title: The cut-over, part 2: one service runs every agent
milestone: R8
wave: 49
priority: P0
size: XL
area: host
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-151, CO-152, CO-154]
owns: [internal/host/**, internal/app/**, internal/config/**, internal/service/**, internal/safety/**, cmd/outreach/**, docker-compose.yml, install.sh, deploy/**, Makefile, scripts/fleet/**, docs/runbooks/install.md, docs/runbooks/fleet-install.md, internal/e2e/*harness_test.go, internal/e2e/host_test.go, internal/e2e/browser_test.go, internal/e2e/publish_test.go]
---

## Context
The second half of the cut-over ([architecture-web.md](../architecture-web.md) §5, §6.3, §6.4, §12): one `outreach` service opens the registry and the sign-in database, runs every agent in-process, and serves the API and the app. The containers per agent, version 1's standalone mode and the old upgrade paths go (decisions 6 and 8).

## Target
A new package `internal/host`, `outreach serve`, Compose and the install script.

## Change
1. **`internal/host`** as in §6.3: `New(cfg Config, reg *fleet.Store, deps Deps, clk clock.Clock) *Host`; `Start`, `Stop`, `Agent(id) (*app.App, bool)`, `Run`; plus `Create(ctx, name, goal) (fleet.Agent, error)` (registry row, `<data>/agents/<id>/`, start), `Pause`/`Resume` (today's pause: the agent keeps running and reading replies and opt-outs, but drafts and sends nothing new; the registry's `state` follows), and `Delete(ctx, id)` (stop, remove its data dir, `fleet.DeleteAgent`). Each agent is built with `config.Config{DataDir: <data>/agents/<id>, AgentID: id, Registry: fleetclient.Local(...)}` and a logger carrying `agent=<id>`. `Run` starts every agent whose state is `running` or `paused`, and stops them all on shutdown.
2. **`outreach serve`**: opens `<data>/outreach.db` (registry) and `<data>/auth.db` (`auth.Open`, CO-151); builds the host and what remains of the environments, browsers, publishing and sampler services; serves `api.New` (CO-153) with `webui.Dist` (CO-152) on `OUTREACH_ADDR` (default `127.0.0.1:7878`; any address with `OUTREACH_CONTAINER=1`, as today); logs the setup link while no owner exists. `OUTREACH_PUBLIC_URL` goes into `auth.Config`. `outreach fleet` goes.
3. **Version 1's standalone mode goes** (§12): `outreach service install|uninstall|status` and `internal/service`; the "no fleet configured" branches in `safety` and `app` (the registry is always present, so the guard always asks it); `make run` now runs `outreach serve` with `./.data`. `app.Build` keeps building `internal/web`'s handler for the tests until CO-170, but `serve` no longer mounts it.
4. **Compose**: one `outreach` service (built from the Dockerfile, volume `outreach-data:/data`, `127.0.0.1:7878`, a memory limit of `${OUTREACH_MEMORY:-1g}`), `docker-proxy`, `browser-1` … `browser-5` and the Postiz services on one internal network; `bot-1` … `bot-5`, `bot-N-net`, the per-bot volumes, ports 7801–7805, the per-bot tokens and owner keys, and `secrets/bot-N.env` go.
5. **`install.sh`**: no per-bot tokens or owner keys; browser keys and Postiz secrets stay; after the stack is up it prints `outreach setup-link`'s output. `scripts/fleet/upgrade-from-v1.sh` is deleted; `open.sh` prints the setup link while needed, else the address.
6. **Runbooks**: `docs/runbooks/install.md` (version 1) is deleted; `fleet-install.md` loses its move from version 1 and points to the guide (rewritten in CO-160).

## Interfaces
- **Consumes:** `auth.Open` and `Service` (CO-151), `webui.Dist` (CO-152), `api.New` and `api.Agents` (CO-153), `fleet.CreateAgent` and friends and `fleetclient.Local` (CO-154).
- **Produces:** `host.New`, `host.Host` and its methods, `host.Config`, `host.Deps`. The slices call `Create`, `Pause`, `Resume` and `Delete`.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- No container is ever created for an agent; the Docker proxy is used only for browsers and publishing (invariant 12).
- Every agent's database and secrets are opened only by its own instance (R8-1). `Stop` drains that agent's jobs before closing its database.

## Ownership
May edit the paths in `owns`, including the deletions in steps 3, 5 and 6. Ask before touching anything else.

## Acceptance
- [ ] `TestHostRunsTwelveAgentsInOneProcess`, `TestStopDrainsJobsBeforeClosing`, `TestDeleteRemovesTheDataDir`.
- [ ] `TestPausedAgentStillReadsRepliesAndOptOuts`.
- [ ] `TestServeLogsSetupLinkUntilOwnerExists`, `TestServeAnswersApiOnlyThroughGate`.
- [ ] Every e2e scenario runs through the host and passes.
- [ ] `docker compose config` is valid, and `sh install.sh` on a Mac brings the stack up and prints a setup link (log in the PR).
- [ ] `make verify` is green.

## References
architecture-web.md §5, §6, §12, §13
