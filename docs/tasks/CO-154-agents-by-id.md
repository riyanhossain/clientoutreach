---
id: CO-154
title: The cut-over, part 1: agents by ID, in-process registry client
milestone: R8
wave: 48
priority: P0
size: XL
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-153]
owns: [internal/fleet/**, internal/fleetclient/**, internal/app/fleet.go, internal/app/fleet_test.go, internal/app/wire.go, internal/app/services*.go, internal/channel/browser/**, internal/safety/fleet*.go, internal/safety/browser.go, internal/config/config*.go, internal/sequence/browser_test.go, internal/sequence/refused_test.go, internal/sequence/send.go, internal/sources/posts/**, internal/summary/**, internal/web/fleetapi*.go, internal/web/fleetconnect*.go, internal/web/channels_browser*.go, internal/web/origin*.go, internal/web/connections_fixture_test.go, internal/web/connections_test.go, internal/web/routes.go, internal/e2e/**, cmd/outreach/fleet.go, cmd/outreach/fleet_test.go]
---

## Context
Today an agent ("bot") is a container in a slot from 1 to 5 and reaches the registry ("fleet") over HTTP with a per-slot token. R8 removes the cap, gives each agent a unique ID, and runs every agent in one process ([architecture-web.md](../architecture-web.md) §6, decisions 5, 6 and 8). This task is the first half of the cut-over (§15, "No bridges"): the registry by agent ID, and an in-process registry client, with every slot-only HTTP piece removed. CO-155 then adds the host. The product is not usable between this task and the slices; CI stays green.

## Target
`internal/fleet` and `internal/fleetclient`, and every caller of their slot-keyed names.

## Change
1. **Migration** `internal/fleet/migrations/0004_agents.sql`: replace `bots` with `agents` (`id TEXT PRIMARY KEY`, `name`, `goal`, `state` `running`|`paused`, `env_slot` NULL, `created_at`) and every `slot`/`holder_slot` column (`server_claims`, `leases`, events, the browser link) with `agent_id TEXT`. No `BETWEEN 1 AND 5`. No data is carried over (decision 8), so tables may be rebuilt empty.
2. **Names** in `internal/fleet`: `Bot` → `Agent`, `Slot int` → `AgentID string` everywhere (store, contacts, servers, suppressions, leases, browser leases, account checks, starting points, events). Add `NewAgentID() string` (`ag_` and 12 lowercase base32 characters from `crypto/rand`), `CreateAgent(ctx, name, goal string) (Agent, error)`, `ListAgents`, `GetAgent`, `SetAgentState`, `DeleteAgent` (the row goes; its suppressions and contact holds stay, §6.3).
3. **`fleetclient`**: keep the interface the agent side uses (check, suppressions, contacts, server pauses and resumes, browser lease, release, act, read, accounts), with `AgentID string` in place of `Slot`. Delete the HTTP client, and the dead `/api/v1/search` call (never registered). Add `fleetclient.Local(deps LocalDeps, agentID string) Client`, which calls the store and the browser service in-process **bound to that one ID**: no method takes an agent ID from its caller (R8-2).
4. **Delete** what exists only because agents were containers: `internal/fleet/api`, `internal/fleet/web`, the bot lifecycle, proxy, poller and instance code in `internal/fleet/app` (keep environments, browsers, publishing and the sampler), `internal/web/fleetapi.go` and `fleetconnect.go` (the `/fleet/v1/` routes and their Gate exemption), and the per-bot tokens and owner keys in `cmd/outreach/fleet.go` (trim it to what remains; CO-155 replaces it).
5. **The agent's identity and registry come from its config.** `config.Config` gains `AgentID string` and `Registry fleetclient.Client`; `internal/app/fleet.go` and `wire.go` stop reading `OUTREACH_BOT_SLOT`, `OUTREACH_FLEET_URL`, `OUTREACH_FLEET_PUBLIC_URL` and `OUTREACH_FLEET_TOKEN` (this task may rewrite those lines of `wire.go`, not only append).
6. **Tests.** The e2e harnesses build agents with `fleetclient.Local`; every existing scenario keeps asserting what it asserts today. Tests of deleted packages go with them.

## Interfaces
- **Consumes:** `app.Services` (CO-153), unchanged.
- **Produces:** `fleet.Agent`, `fleet.NewAgentID`, `CreateAgent`, `ListAgents`, `GetAgent`, `SetAgentState`, `DeleteAgent`; `fleetclient.Local`, `fleetclient.LocalDeps`; `config.Config.AgentID` and `.Registry`. CO-155 builds the host on these.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- Invariants 9 (ask the registry first) and 10 (shared lists only grow) hold; R8-1 and R8-2 are new. Every branch of `safety` you touch stays tested.
- One migration, in this task only. Don't rename packages (§11).

## Ownership
May edit the paths in `owns`, including deleting the packages named in step 4. Ask before touching anything else.

## Acceptance
- [ ] `TestAgentIDsAreUniqueAndWellFormed` (10,000 IDs, all `ag_` + 12 base32, no repeats).
- [ ] `TestNoCapOnAgents` (12 agents created and listed).
- [ ] `TestLocalClientActsOnlyAsItsAgent` (a suppression and a lease made through A's client carry A's ID; there is no way to pass B's).
- [ ] `TestDeleteAgentKeepsSuppressionsAndHolds`, `TestLeaseHolderIsAnAgentID`.
- [ ] Every existing test in `fleet`, `safety`, `channel/browser`, `sources/posts`, `summary` and `e2e` passes after the rename.
- [ ] `grep -rE 'OUTREACH_BOT_SLOT|OUTREACH_FLEET_TOKEN|OUTREACH_FLEET_URL' --include=*.go .` finds nothing.
- [ ] `make verify` is green.

## References
architecture-web.md §6.1–§6.3, §12, §13 · architecture-fleet.md §5–§7
