---
id: CO-173
title: Agents list oldest first, so the fleet test stops flaking (micro-task)
milestone: R8
wave: 47
priority: P0
size: S
area: fleet
difficulty: D1
profile: copilot-auto
reviewers: []
depends_on: [CO-154]
owns: [internal/fleet/agents.go, internal/fleet/agents_test.go]
---

## Context
Since CO-154 (#460), `main`'s CI fails about half the time on `TestEnvironmentsShowTheirAgentsAccountsAndHolder` (`internal/fleet/app`). `ListAgents` says "every agent, oldest first", but it sorts by `created_at, id`. In tests the fake clock gives every agent the same `created_at`, so the tie is broken by the agent ID, which is random (`ag_` plus 12 random characters). The two agents come back in a random order, and the test expects creation order.

## Target
`internal/fleet/agents.go`, `internal/fleet/agents_test.go`.

## Change
1. In `ListAgents`, order by `created_at, rowid` instead of `created_at, id`. The `agents` table is an ordinary rowid table (migration `0004_agents.sql`), so `rowid` is insertion order.
2. Add one test that creates several agents at the same instant and checks that `ListAgents` returns them in creation order.

Nothing else changes. Don't touch the `fleet/app` test; it becomes deterministic with this fix.

## Interfaces
- **Consumes:** the `agents` table (CO-154).
- **Produces:** nothing new; `ListAgents` keeps its signature and its documented order.

## Constraints
- Touch only the paths in `owns`. No migration.
- Never contact a real person or a live account.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestListAgentsKeepsCreationOrderWithinTheSameInstant` (or similar) passes in `internal/fleet`.
- [ ] `go test -race -count=20 -run TestEnvironmentsShowTheirAgentsAccountsAndHolder ./internal/fleet/app/` passes all 20 runs (paste the output).
- [ ] `make verify` is green.

## References
CO-154 #460 · architecture-web §6.2
