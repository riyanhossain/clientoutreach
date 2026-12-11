---
id: CO-180
title: The lead page can stop contact and send the owner's own answer
milestone: R8
wave: 54
priority: P2
size: M
area: inbox
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-158]
owns: [internal/inbox/**, internal/api/leads*.go, web/src/routes/leads/**, internal/app/services.go, internal/app/wire.go]
---

## Context
Follow-up #490, found by CO-158. The approved lead mockup has two buttons the product never had:
- **Stop contact:** the owner stops all contact with this one lead.
- **Write my own:** the owner writes the answer instead of using the drafted one.

The guardrails stay untouched: stopping uses the do-not-contact path, and the owner's answer still goes through approval and `safety.Guard`.

## Target
Two routes and the two buttons on the lead page.

## Change
1. **Stop contact:** `POST /api/agents/{id}/leads/{lid}/stop`. It does exactly what a "stop" reply does today in the inbox:
   - suppress the lead's address through `safety.Guard.Suppress`, which also reaches the shared list for every agent;
   - cancel the lead's planned messages and enrollment;
   - record the action.
   Reuse the inbox's stop handling (export one function from `internal/inbox` if needed) rather than writing a second path. The lead page shows the lead as stopped. Stopping is permanent and can't be undone from this screen, matching today's opt-out rule.
2. **Write my own:** `POST /api/agents/{id}/leads/{lid}/reply` with `{subject, body}`.
   - With a drafted answer waiting, it replaces that draft's subject and body (the original stays in `original_body`, as an edit does today).
   - With none waiting, it queues a new reply draft for approval the way `inbox.draftReply` does, marked as written by the owner.
   - Either way it lands in Approvals, and nothing is sent without approval and the guard.
   - Opt-out footer rules for replies stay as they are today.
3. **Screen:** **Stop contact** opens a confirm dialog naming the lead and the address. **Write my own** opens an editor on the lead page, then links to the item in Approvals.

## Constraints
- Touch only the paths in `owns`. No migration. If a column is needed, `ask`.
- The agent ID comes from `agentOf`, and the lead ID must be a whole number (coding standards §10).
- Never contact a real person or a live account. Tests use the existing fakes.

## Acceptance
- [ ] `TestStopContactSuppressesAndCancelsAsAStopReply`: the address is in the local and shared do-not-contact lists, planned messages are cancelled, and a later send is refused by the guard.
- [ ] `TestOwnersOwnAnswerWaitsForApproval`: both with and without a drafted answer; nothing is sent before approval.
- [ ] A cross-agent test for both routes.
- [ ] Vitest for the dialog and editor logic, and screenshots at 1440 px (light and dark) of both.
- [ ] `make verify` is green.

## References
#490 · CO-158 #479 · architecture §9 (invariants), architecture-fleet §10 (guardrails are not settings)
