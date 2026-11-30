---
id: CO-106
title: The unresolved-send alert handles posts (micro-task)
milestone: R5
wave: 31
priority: P0
size: S
area: sequence
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-096]
owns: [internal/sequence/jobs*.go, internal/sequence/unresolved_test.go]
---

## Context
CO-096 (#336) found this. Since CO-096, `safety.Guard.Unresolved` returns post hand-offs with an unknown outcome beside emails, and a post's ledger row has `PostTargetID` set and `MessageID` 0. `sequence`'s `alertUnresolved` (`internal/sequence/jobs.go:247`) calls `messages.Get(e.MessageID)` for every entry, so once CO-100 hands a post over and its outcome is unknown, that call fails. With it fails the whole sweep, and with that the alerts for unresolved **emails**.

This micro-task fixes it before CO-100. It runs on Claude because `sequence` is safety code (coding standards §6). Names: architecture-fleet §15.3 and §15.5.

## Target
`internal/sequence/jobs.go`, and a new test file.

## Change
1. **`alertUnresolved`** handles each entry by its kind:
   - **email** (`MessageID` set): exactly as today;
   - **post** (`PostTargetID` set): one `needs_review` alert per entry, naming the network (`e.Channel`) and never a lead. For example: "A post to bluesky was interrupted before Postiz confirmed it. It will not be retried: check the network, then mark it published or not on the Channels screen."
2. **The alerts' de-duplication** stays as today for emails. A post's alert is keyed by its ledger row, so a second sweep doesn't raise it again.

## Interfaces
- **Consumes:** `safety.Guard.Unresolved`, `safety.LedgerEntry.PostTargetID` (CO-096), the alerts package as `alertUnresolved` uses it today.
- **Produces:** nothing new.

## Constraints
- An unresolved email behaves exactly as before; existing tests pass unchanged.
- No post body in an alert, a log or an action.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestUnresolvedPostRaisesOneAlertNamingTheNetwork`
- [ ] `TestUnresolvedPostDoesNotStopEmailAlerts` (a post and an email are both unresolved; both alerts are raised)
- [ ] `TestUnresolvedEmailAlertUnchanged`
- [ ] `make verify` is green.

## References
architecture-fleet §15.3 and §15.5 · CO-020, CO-096, CO-100
