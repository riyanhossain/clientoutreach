---
id: CO-063
title: One mail server shared by the fleet
milestone: R3
wave: 22
priority: P0
size: M
area: fleet
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-055, CO-061]
owns: [internal/fleet/migrations/0002_mail_server.sql, internal/fleet/servers*.go, internal/fleet/contacts.go, internal/fleet/schema_test.go, internal/fleet/api/**, internal/fleetclient/**, internal/safety/fleet*.go, internal/sequence/refused_test.go]
---

## Context
Every bot's own_server mailboxes share one server address, so the server-wide ramp and a refusal that names the server must hold across the fleet, not per bot (PRD-v2 §9.2–9.3). Names and rules: architecture-fleet §13.

## Change
1. **Fleet migration `0002_mail_server.sql`:** `server_sends` (server IPv4, day, count) and `server_pauses` (server IPv4, reason, paused_at, resumed_at).
2. **The fleet API:** `Check` carries the sending mailbox's server and answers `fleet_server_cap` or `fleet_server_paused`. A confirmed own_server send is counted once, even if its claim repeats.
3. **A server pause** reported by one bot holds every bot. The owner's Resume on any bot lifts it.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Fail closed: no answer from the fleet still blocks a send.
- Only this task touches a migration while it's open.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestServerRampCountsEveryBot`
- [ ] `TestRepeatedClaimCountsOnce`
- [ ] `TestRefusalHoldsEveryBot`
- [ ] `TestOwnerResumesServer`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
