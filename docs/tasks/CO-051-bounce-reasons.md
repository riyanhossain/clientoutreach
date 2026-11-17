---
id: CO-051
title: Bounce reports say why
milestone: R3
wave: 18
priority: P0
size: S
area: email
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-048]
owns: [internal/channel/channel.go, internal/channel/email/parse.go, internal/channel/email/parse_test.go]
---

## Context
Mailbox health (PRD-v2 §9.3) treats a refusal as spam or blocklisting differently from an unknown address, and a refusal that names the server's address pauses every mailbox on it. Today a bounce is recognised but its reason is never read. Names and rules: architecture-fleet §13.

## Change
1. `channel.Outbound` gains `MailboxID`; `channel.Inbound` gains `MailboxID`, `Refused` and `RefusedIPs` (additive; architecture-fleet §13.2).
2. When parsing a delivery report, read each recipient's `Status` and `Diagnostic-Code`.
3. Set `Refused` only when the report clearly says spam, policy, blocked or listed: for example status `5.7.x` with such wording, or a named blocklist. An unknown user (`5.1.1`), a full mailbox or a temporary failure is never a refusal.
4. Collect any IPv4 addresses named in the diagnostic text into `RefusedIPs`.
5. A report that can't be read still counts as a bounce, exactly as today.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Conservative: when in doubt it's not a refusal, because a false refusal can pause a whole server.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSpamRefusalIsMarked`
- [ ] `TestBlocklistRefusalNamesIPv4`
- [ ] `TestUnknownUserIsNotARefusal`
- [ ] `TestMalformedReportStillBounces`
- [ ] Real-world report fixtures from at least three providers' formats, with addresses replaced by example.com
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
