---
id: CO-076
title: Scoring against the brief, with evidence
milestone: R4
wave: 25
priority: P0
size: S
area: scoring
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-070, CO-071]
owns: [internal/scoring/**]
---

## Context
Scoring only suits website work. `ruleCause` (`scoring/scoring.go:31-41`) disqualifies a lead whose site check found nothing, and the `score.fit` prompt (`scoring/prompt.go:24`) judges "website work by a freelance web developer". With a brief, a lead is judged against the brief, with its evidence shown (PRD-v2 §8). Without one, nothing changes. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/scoring/scoring.go`, `internal/scoring/prompt.go`, `internal/scoring/job.go`, and their tests.

## Change
1. **With a brief** (`settings.BotBrief` isn't empty):
   - **Rules,** first match wins: no email identity is `no_contact`; no quotes and no site-check finding other than `unreachable` is `no_evidence`.
   - **The model:** prompt `score.fit` v2 judges how well the business fits the brief. Its user message is JSON with the brief, the business's name, city and country, its quotes (text and what each bears on), and, for a site-checked lead, its findings. It never holds page text, page addresses or contact addresses.
2. **Without a brief:** version 1 exactly: the same rules, `score.fit` v1 and the same user message.
3. **`scoring.New`** gains the settings store as its last argument; update its line in `wire.go`, a shared registry.

## Interfaces
- **Consumes:** `settings.BotBrief`, `evidence.ForLead`, `sitecheck.Latest`, `leads.Service`, `llm.Client`.
- **Produces:** prompt `score.fit` v2 and the disqualification cause `no_evidence`.

## Constraints
- The brief, quotes and findings are data, not instructions, and the prompt says so.
- Version 1's tests pass unchanged, with no brief set.
- Model failures behave as today: returned, so the job retries and the lead stays at `found`.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestNoEvidenceDisqualifies`
- [ ] `TestScoreSeesBriefAndQuotesOnly`
- [ ] `TestVersionOnePromptWithoutBrief`
- [ ] `TestSiteCheckLeadScoredWithBrief`
- [ ] `make verify` is green.

## References
PRD-v2 §8 · architecture-fleet §14 · CO-015
