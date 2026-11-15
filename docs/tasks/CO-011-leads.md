---
id: CO-011
title: Leads, identities and pipeline
milestone: R1
wave: 3
priority: P0
size: L
area: leads
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-003]
owns: [internal/leads/**]
---

## Context
A lead is one person or business, however many sources or addresses it was found through. This package stores leads and their contact identities, merges duplicates, and moves leads through the pipeline, recording every move ([PRD §6.1](../PRD.md#61-lead-hunting), [§6.2](../PRD.md#62-lead-pipeline)). Read [architecture §3.1 `leads`](../architecture.md#31-exported-interfaces), [§4](../architecture.md#4-database) and review focus 2 in the [tasks README](./README.md#review-focus).

## Target
`internal/leads/leads.go`, `internal/leads/normalize.go`, `internal/leads/freemail.go`, `internal/leads/stage.go`, `internal/leads/csv.go`.

## Change
1. **Normalising.**
   - `NormalizeDomain`: lower-case; strip scheme, `www.`, port, path, query and fragment. `https://WWW.Example.com:443/a?b#c` → `example.com`. Empty or unparsable input → `""`.
   - `NormalizeEmail`: trim and lower-case. Do not strip dots or `+tags`. Input without exactly one `@` and a dot in the domain → `""`.
   - `IsFreeMail`: true for an embedded list of public mailbox domains, at least: `gmail.com`, `googlemail.com`, `outlook.com`, `hotmail.com`, `live.com`, `msn.com`, `yahoo.com`, `ymail.com`, `icloud.com`, `me.com`, `mac.com`, `aol.com`, `proton.me`, `protonmail.com`, `gmx.com`, `gmx.net`, `mail.com`, `zoho.com`, `yandex.com`, and country variants of Yahoo, Outlook, Hotmail and GMX.
2. **`Upsert`.** Finds an existing lead in this order, and otherwise creates one:
   1. same `(source, source_ref)`;
   2. any identity in `NewLead.Identities` already stored (`channel`, `normalized`);
   3. for a `business` with a website: same normalised domain, **unless** `IsFreeMail(domain)`.

   A new lead starts at stage `found` and records `lead.found`. A match adds any new identities, fills empty fields (never overwrites a non-empty one), and records `lead.merged` with the matching rule in `Detail`. Returns `created`.
3. **Identities.** `AddIdentity` normalises by kind (`email` through `NormalizeEmail`, `url` through `NormalizeDomain`, `handle` lower-cased without a leading `@`). An identity that already belongs to another lead returns `ErrIdentityTaken`.
4. **Stages.** `SetStage` enforces:
   - forward moves along `found → qualified → contacted → replied → positive → call_booked → won`, skipping allowed;
   - any stage → `lost`, `disqualified` or `do_not_contact`;
   - nothing leaves `do_not_contact`, ever;
   - a `cause` starting with `manual:` allows any other move.

   An illegal move returns `ErrIllegalStage` and changes nothing. A legal one updates the lead and records `lead.stage_changed` with `{"from","to","cause"}` in one transaction.
5. **`SetScore`.** Stores score and reason, records `lead.scored`. Score outside 0–100 is an error.
6. **`List`.** `Filter{Stages []Stage; Segment, Country, Query string; Limit, Offset int}`; `Query` matches name or domain by substring; newest first; limit default 50, cap 500.
7. **`ImportCSV`.** Header row required with columns `name,website,email,country,city,segment` (any order; `name` required). Each row goes through `Upsert` with source `csv` and `source_ref` = the normalised email or domain. Bad rows are skipped and reported; the import continues. Stops with an error above 10,000 rows. `ImportResult{Created, Merged, Skipped int; Errors []RowError}` with `RowError{Line int; Message string}`.

## Interfaces
- **Consumes:** `actionlog.Log`, `clock.Clock`, `store.InTx`, the `leads` and `lead_identities` tables.
- **Produces:** everything under `// leads` in architecture §3.1, plus `leads.Filter`, `leads.ImportResult`, `leads.RowError`, `leads.ErrIllegalStage`, `leads.ErrIdentityTaken`, and one constant per stage (`StageFound` … `StageDoNotContact`).

## Constraints
- Country is an ISO 3166-1 alpha-2 code in upper case, or empty.
- No network access. This package only stores and compares.

## Ownership
May edit `internal/leads/**`.

## Acceptance
- [ ] `TestNormalizeDomain` and `TestNormalizeEmail`: table tests including the examples above, `http://example.com/`, `EXAMPLE.com.`, and garbage input.
- [ ] `TestUpsertMergesURLFormsOfOneSite` (review focus 2): `http://www.example.com` then `https://example.com/contact` → one lead, one `lead.merged`.
- [ ] `TestUpsertDoesNotMergeOnFreeMailDomain` (review focus 2): two businesses whose only link is a `gmail.com` address or website → two leads.
- [ ] `TestUpsertMergesOnSharedIdentity`, `TestUpsertSameSourceRefIsIdempotent`.
- [ ] `TestMergeNeverOverwritesExistingFields`.
- [ ] `TestStageMovesForwardAndSkips`, `TestStageCannotMoveBackwardWithoutManualCause`, `TestNothingLeavesDoNotContact` (including with a `manual:` cause).
- [ ] `TestStageChangeIsRecordedInSameTransaction`.
- [ ] `TestAddIdentityTakenByAnotherLead`.
- [ ] `TestImportCSVSkipsBadRowsAndReportsLines`; `TestImportCSVRejectsMissingNameColumn`.

## References
[PRD §6.1, §6.2](../PRD.md#61-lead-hunting) · [architecture §3.1, §4](../architecture.md#31-exported-interfaces)
