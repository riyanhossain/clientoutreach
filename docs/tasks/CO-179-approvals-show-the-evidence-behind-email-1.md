---
id: CO-179
title: Approvals shows the evidence email 1 is built on
milestone: R8
wave: 54
priority: P2
size: S
area: drafting
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-157]
owns: [internal/store/migrations/0007_message_built_on.sql, internal/drafting/**, internal/message/**, internal/api/approvals*.go, web/src/routes/approvals/**, internal/store/schema_test.go]
---

## Context
Follow-up #480, found by CO-157. When drafting a sequence, the model must name the one piece of evidence step 1 is built on: a quote's id or a finding's code (`built_on`, `internal/drafting/prompt.go`). Drafting checks it and then drops it, so the Approvals screen shows the lead's quotes and findings with nothing marking which one the email rests on. The model does not mark exact words, so highlighting phrases inside the email is not possible. The honest version marks the evidence itself.

## Target
Store `built_on` with the drafted step 1, and show it on Approvals.

## Change
1. **Migration** `internal/store/migrations/0007_message_built_on.sql`: `ALTER TABLE messages ADD COLUMN built_on TEXT NOT NULL DEFAULT ''`. This is a new file; never edit a merged migration.
2. **Drafting:** when the sequence is saved, step 1's message row gets the reply's trimmed `built_on`. Other steps and replies keep `''`.
3. **API:** the approval item's quotes and findings each gain `"built_on": true` for the one that step 1 names (a quote by its id, a finding by its code). There is no change for items without one, such as drafts made before this migration.
4. **Screen:** that quote or finding is highlighted in the aside, with a short label: "Email 1 is built on this". Colour comes from the tokens (teal on data), with no new colours.

## Constraints
- Touch only the paths in `owns`. This is the only migration task in flight.
- Never contact a real person or a live account. Tests use the existing fakes.

## Acceptance
- [ ] `TestSequenceStoresWhatStepOneIsBuiltOn` (drafting).
- [ ] `TestApprovalMarksTheEvidenceStepOneIsBuiltOn` (api), plus an older draft with `''` that marks nothing.
- [ ] Vitest for the marking, and a screenshot at 1440 px (light and dark) of an item with a marked quote.
- [ ] `make verify` is green.

## References
#480 · CO-157 #477 · architecture §5 (schema changes are new migration files)
