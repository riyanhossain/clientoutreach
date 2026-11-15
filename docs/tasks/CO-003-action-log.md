---
id: CO-003
title: Action log
milestone: R0
wave: 2
priority: P0
size: S
area: actionlog
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-002]
owns: [internal/actionlog/**]
---

## Context
Everything the dashboard shows comes from one append-only log ([PRD §7.1](../PRD.md#71-the-action-log)). Every package records what it did here, usually in the same transaction as the change itself ([architecture §9, invariant 4](../architecture.md#9-invariants)). Read [§3.1 `actionlog`](../architecture.md#31-exported-interfaces) and [§6.1](../architecture.md#61-action-types).

## Target
`internal/actionlog/actionlog.go`, `internal/actionlog/types.go`.

## Change
1. **`types.go`.** One exported string constant per action type in architecture §6.1, named in Go style (`SystemStarted = "system.started"`, `LeadStageChanged = "lead.stage_changed"`, and so on), plus `ResultSuccess`, `ResultFailed`, `ResultSkipped`.
2. **`Record` / `RecordTx`.** Insert one `actions` row and return its id.
   - `At` defaults to the clock's now when zero.
   - `Result` defaults to `success` when empty.
   - `Type` must be one of the constants; anything else returns an error and writes nothing.
   - Zero `CampaignID`, `LeadID` and `VariantID` are stored as `NULL`.
   - `Detail` is stored as JSON; a nil map is stored as `{}`.
3. **`List`.** Rows matching the filter, newest first. `Limit` defaults to 100 and is capped at 1,000. Zero `Since`/`Until` mean unbounded.
4. **`CountByType`.** Counts per type for the same filter, ignoring `Limit` and `Offset`.

## Interfaces
- **Consumes:** `*sql.DB` from `store.Open`, `clock.Clock`, `store.Ms`.
- **Produces:** `actionlog.New`, `(*Log).Record`, `(*Log).RecordTx`, `(*Log).List`, `(*Log).CountByType`, `actionlog.Entry`, `actionlog.Filter`, `actionlog.Result`, and the type constants.

## Constraints
- The log never updates or deletes. There is no such method.
- `Detail` must never hold message bodies, secrets or full email addresses of leads; callers pass ids. State this in the `Entry` doc comment.

## Ownership
May edit `internal/actionlog/**`.

## Acceptance
- [ ] `TestRecordDefaultsAtAndResult`.
- [ ] `TestRecordRejectsUnknownType`: no row is written.
- [ ] `TestRecordStoresZeroIDsAsNull`: read back with raw SQL.
- [ ] `TestRecordTxRollsBackWithTransaction`: a `RecordTx` inside an `InTx` that returns an error leaves no row.
- [ ] `TestListFiltersAndOrders`: by type, channel, lead, campaign and time window; newest first; limit cap of 1,000.
- [ ] `TestCountByType`.
- [ ] `TestEveryArchitectureTypeHasAConstant`: the test lists the §6.1 names and checks each is accepted.

## References
[architecture §3.1, §6.1, §9](../architecture.md#31-exported-interfaces) · [PRD §7.1](../PRD.md#71-the-action-log)
