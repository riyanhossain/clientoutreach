---
id: CO-061
title: Mailboxes and preflight on screen
milestone: R3
wave: 21
priority: P0
size: L
area: web
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-053, CO-055, CO-056, CO-057, CO-058, CO-059]
owns: [internal/channel/email/email.go, internal/channel/email/email_test.go, internal/web/connections*.go, internal/web/fleetconnect*.go, internal/web/templates/settings/connections.html, internal/summary/**, internal/fleetclient/types.go, internal/fleet/web/needs*.go]
---

## Context
R2's Connections screen shows one mailbox; the table of several arrives with the pool. The owner adds mailboxes in three ways, runs the preflight, and resumes a paused mailbox, all on screen (PRD-v2 §9.2–9.4). Names and rules: architecture-fleet §13.

## Change
1. **The mailbox table and the add form**, as in `design/out/connections.html`: add (the three ways, own_server now selectable, test before saving as in CO-040), remove, Resume, and the mail-server panel (host, IPv4).
2. **The preflight panel per domain:** check, send a test to an address the owner types (through `sequence.Runner.SendPreflightTest`, then `pool.RecordTestSent`), and "It arrived" (`pool.ConfirmTest`). Match the screen's labels, and whether it asks for the DKIM selector, to `docs/runbooks/mail-server.md` (CO-052).
3. **Remove CO-049's temporary refusal** of `own_server` in `connections.go` and `fleetconnect.go` when the handlers switch to `pool.Add` and the preflight.
4. **The fleet's first-run mailbox call** (`/fleet/v1/connections/mailbox`) adds a mailbox to the pool.
5. **Health per mailbox.** `email.Channel` reports each mailbox's health (an IMAP sign-in for that mailbox only, as `Health` does today), and the channel's own `Health` covers the pool: `ok` while any sendable mailbox is ok. The table and the Channels screen use these, not version 1's single mailbox.
6. **`Summary.Senders`** counts mailboxes (Healthy, Ramping, Paused). `NeedsYou` gains `SpotChecks` and paused mailboxes, and the fleet's Needs-you list shows them.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- A password is write-only, as in CO-040; no page, log or error carries one.
- Plain words; no container names or file paths.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestAddThreeMailboxes`
- [ ] `TestPreflightPerDomain`
- [ ] `TestTestMessageOnlyToAnAddressTheOwnerTyped`
- [ ] `TestResumeIsTheOnlyWayOut`
- [ ] `TestPageNeverContainsASecret`
- [ ] `TestSummarySendersCountsMailboxes`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
