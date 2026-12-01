---
id: CO-148
title: One forged report no longer pauses the whole mail server (follow-up #213)
milestone: R7
wave: 48
priority: P1
size: M
area: pool
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-057, CO-063, CO-147]
owns: [internal/pool/health.go, internal/pool/health_test.go, internal/pool/fixture_test.go, internal/e2e/pool_test.go, internal/e2e/pool_harness_test.go]
---

## Context
Follow-up #213, from the security review of CO-059. A lead who received a real message can email back a forged delivery report that refuses the message and names the owner's server IPv4. Today one such refusal pauses every own_server mailbox (`pool.Record`, architecture-fleet §13.3). It fails safe, because a pause sends nothing, but one lead can stall a bot again and again.

**The owner decided (2026-12-01):** a refusal naming the server pauses only the mailbox it came to. Every own_server mailbox pauses when refusals naming the server come from two different receiving domains within the window, or when the daily blocklist check finds the server listed. That check is unchanged. The new rule is in architecture-fleet §13.3 and PRD-v2 §9.

## Target
`pool.Record` in `internal/pool/health.go`, its tests, and the R3 pool e2e.

## Change
1. **A refusal that names the server** (`Event.NamesServer`) is recorded as today, then:
   - Count the distinct receiving domains among refusal events that name the server, across every own_server mailbox, in the window. A receiving domain is the lower-cased domain part of the refused message's `messages.to_addr`.
   - The window runs from the later of 7 days ago and the most recent `resumed_at` of any own_server mailbox.
   - **Two or more domains:** pause every own_server mailbox for `server_refused`, exactly as today, which also reports to the fleet.
   - **One domain:** this refusal counts like any other refusal. The health verdict pauses only the event's mailbox, for `refused`.
2. **The same report read twice still counts once** (`ON CONFLICT (kind, message_id)`). Two refusals from one domain are still one domain.
3. **Nothing else changes:**
   - the daily blocklist check (`mailserver.check`) still pauses every own_server mailbox on its own;
   - a refusal that doesn't name the server still pauses its mailbox;
   - the fleet's server pause and resume are untouched.

## Interfaces
- **Consumes:** `mailbox_events`, `messages.to_addr`, `mailboxes.way` and `resumed_at`; CO-063's fleet report on `server_refused`.
- **Produces:** no new names.

## Constraints
- Never weaken another guardrail. A paused mailbox still sends nothing, and only the owner's Resume lifts a pause.
- One transaction, as `Record` already uses. No schema change: `mailbox_events.message_id` joins to `messages`.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestOneDomainRefusalNamingServerPausesOnlyItsMailbox`: one refusal naming the server pauses that mailbox for `refused`. Every other own_server mailbox stays ok, and nothing is reported to the fleet.
- [ ] `TestTwoDomainsRefusingNamingServerPauseAll`: refusals naming the server from two receiving domains within 7 days pause every own_server mailbox for `server_refused`.
- [ ] `TestRefusalsFromOneDomainCountOnce`: two refusals naming the server, both from one domain, are one domain.
- [ ] `TestResumeStartsTheServerWindowAgain`: after the owner resumes, an older refusal from another domain doesn't count.
- [ ] The e2e `TestRefusalNamingServerPausesAll` now sends two refusals from two domains. A one-domain case shows only one mailbox paused.
- [ ] `make verify` is green.

## References
#213 · CO-051 · CO-057 · CO-063 · architecture-fleet §13.3 · PRD-v2 §9
