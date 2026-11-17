---
id: CO-052
title: The mail-server runbook
milestone: R3
wave: 18
priority: P1
size: M
area: docs
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-048]
owns: [docs/runbooks/mail-server.md]
---

## Context
Volume comes from the owner's own mail server on a rented machine (PRD-v2 §9.2). Setting it up is the owner's step, from a runbook. Stalwart is the proposed server; its licence, memory needs and management interface must be confirmed before anything depends on it. Names and rules: architecture-fleet §13.

## Change
1. **Check current official sources** for Stalwart: its licence (and whether any feature this needs is paid), its memory needs at a few mailboxes, how domains, mailboxes and DKIM keys are created, and its management interface. Cite each fact with its source and the date you read it. If Stalwart doesn't fit, a paid feature for example, say so and name a free alternative in the PR. Don't switch on your own.
2. Write `docs/runbooks/mail-server.md` for someone who isn't an engineer: renting the machine (fixed IPv4, at least 2 GB, port 25 open, a reverse name the owner can set), installing the server, one domain per bot identity with 3 to 5 mailboxes, and every DNS record the product's preflight checks (MX, SPF, DKIM, DMARC, PTR), with examples using example.com.
3. Then: adding each mailbox in the bot's Connections screen, running the preflight, sending the test, and what the server-wide ramp means for the first six weeks.
4. Say plainly that no part of the product, and no agent, ever logs in to the server.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- No real domain, address, IP or password anywhere; use example.com and documentation IP ranges (192.0.2.0/24).
- Docs only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Every fact about Stalwart cites a source and a date
- [ ] The records match what CO-050 checks
- [ ] A reader can follow it without editing a file in this repository
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
