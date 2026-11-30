---
id: CO-070
title: R4 schema and shared names
milestone: R4
wave: 24
priority: P0
size: M
area: store
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-064]
owns: [internal/store/migrations/0003_strategy_evidence.sql, internal/store/schema_test.go, internal/store/strategy_evidence_test.go, internal/actionlog/types*.go, internal/evidence/store*.go, internal/campaign/campaign.go, internal/campaign/campaign_test.go, internal/campaign/sourceconfig*.go, internal/llm/client.go, internal/web/settings.go, internal/web/settings_test.go, internal/web/costs.go]
---

## Context
R4's one migration and the names every other R4 task builds on: the strategist (CO-074), evidence (CO-075 to CO-077), web sources (CO-079) and the screens. Today `campaign.validate` accepts only `osm` and `manual` (`campaign.go:165`), and a campaign's source config is a private type in `campaign/jobs.go`. The model tasks are score, classify, extract, draft, reply and review (`llm/client.go:15`). The next instance migration is `0003`. Names and rules: architecture-fleet §14.1–14.3 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/store/migrations/0003_strategy_evidence.sql`, `internal/store/schema_test.go`, `internal/actionlog/types.go`, `internal/evidence/store.go`, `internal/campaign/campaign.go`, `internal/campaign/sourceconfig.go`, `internal/llm/client.go`, `internal/web/settings.go`, `internal/web/costs.go`, and their tests.

## Change
1. **Migration `0003_strategy_evidence.sql`**, with a header comment like `0002`'s:
   - `strategies` as architecture-fleet §14.1, with CHECKs on `status` and `origin`, `based_on` referencing `strategies (id)`, and a partial unique index that allows one row with status `approved`;
   - `evidence` as §14.1: `lead_id` references `leads (id)`, a CHECK on `bears_on`, UNIQUE (`lead_id`, `page_url`, `quote`), and triggers that refuse UPDATE and DELETE, as `mailbox_events` does;
   - `campaigns.strategy_id INTEGER NULL REFERENCES strategies (id)`.
2. **The evidence store** (`internal/evidence/store.go`): `Quote`, `Add` and `ForLead` as §14.2.
   - `Add` writes in the caller's transaction. A repeat of the same lead, page and quote is a no-op.
   - It refuses an empty quote or page address, and a `bears_on` other than `what`, `who` or `need`.
   - `ForLead` returns the lead's quotes oldest first.
3. **Campaigns:**
   - `Campaign.StrategyID`, stored as NULL for 0 and read back as 0, in every insert, update and scan.
   - `validate` accepts source `web`.
   - `SourceConfig`, `EvidenceSiteCheck` and `EvidenceQuotes` go in a new `sourceconfig.go`. Decoding a config with no `evidence` gives `site_check` (its `UnmarshalJSON`), so every osm config from before R4 keeps the site check.
   - `Save` refuses an `osm` or `web` campaign whose config doesn't decode, or names another kind of evidence.
4. **Action types:** the nine of §14.3, each a constant in `types.go` and known to `knownType`.
5. **The model task `plan`:**
   - `llm/client.go`'s comment lists it;
   - `llmTasks()` in `web/settings.go` gains it, so Settings offers a model for it;
   - `taskName` in `web/costs.go` names it "Planning strategies".

## Interfaces
- **Consumes:** `store.InTx`, the migration runner, `actionlog.Log`.
- **Produces:** the two tables and the new column, `Campaign.StrategyID`, `campaign.SourceConfig`, `campaign.EvidenceSiteCheck`, `campaign.EvidenceQuotes`, source `web`, `evidence.Quote`, `evidence.Add`, `evidence.ForLead`, the nine action types, and the `plan` task.

## Constraints
- Additive only: every existing test passes unchanged, and no merged migration is edited. One exception (PM, 2026-11-30): `TestMigration0002AddsPoolTables` checks that the applied versions start with "1 2" instead of equalling them, since any later migration breaks an exact match.
- Only this task touches a migration while it's open (tasks README, rule 3).
- `campaign.go` is 378 lines and must stay under 400: put the new config code in `sourceconfig.go`.
- Names only: no job, prompt or screen uses them yet. `campaign/jobs.go` keeps its private config type until CO-079 replaces it.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMigration0003AddsStrategyAndEvidence`
- [ ] `TestOnlyOneApprovedStrategy`
- [ ] `TestEvidenceIsAppendOnly`
- [ ] `TestSaveAcceptsWebSourceAndStrategyID`
- [ ] `TestOSMConfigWithoutEvidenceIsSiteCheck`
- [ ] `TestModelTasksIncludePlan`
- [ ] `make verify` is green.

## References
PRD-v2 §7 and §8 · architecture §4 and §9 · architecture-fleet §14
