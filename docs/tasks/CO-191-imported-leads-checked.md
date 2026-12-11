---
id: CO-191
title: Imported and hand-added leads are checked, scored and explained
milestone: R9
wave: 58
priority: P1
size: M
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-183, CO-197]
owns: [internal/api/leads.go, internal/api/leads_test.go, internal/api/leads_fixture_test.go, web/src/routes/leads/Leads.tsx, web/src/routes/leads/format*.ts, web/src/routes/leads/types.ts]
---

## Context
A lead from a CSV file or typed in by hand is never site-checked or scored (`internal/api/leads.go`, `addLead` and `importLeads`). It reaches a campaign only if the owner moves it to Qualified by hand, and nothing on the Leads list says why a lead cannot be contacted.

## Target
Imported and hand-added leads go through the same checks as found ones, and the Leads list says why a lead cannot be contacted (architecture-r9 §6.3).

## Change
1. **Queue the site check.** After `addLead` and `importLeads`, enqueue `sitecheck.run` for each new lead that has a website, with the dedupe key the map source uses. Scoring follows the site check, and verification follows scoring (CO-197), as for any lead.
2. **A lead with no website** is not site-checked. Read `internal/scoring` and say in the PR what happens to it: if it can be scored without a site check, queue `lead.score`; if not, it stays at `found` and its label says so.
3. **The list says why.** Each lead in `GET /api/agents/{id}/leads` carries `campaign.Service.Contactable`'s answer: whether it can be contacted and, if not, the reason. The Leads list shows a short label for each reason, for example "No mail server".
4. **The import answer** carries the row messages the lead store now gives when it drops an address (CO-182). Show them.
5. **A move to Qualified by hand** is the owner saying the lead is real. When `setStage` moves a lead to `qualified`, record the owner's verdict through `verify.Decide`, so the rule "only a verified lead is drafted" has no side door.

## Interfaces
- **Consumes:** `campaign.Service.Contactable` and its reasons (CO-183); `verify.Service.Decide` (CO-197); `leads.ImportResult` (CO-182).
- **Produces:** the `contact` object in the leads list JSON.
- The lead page and its routes belong to CO-198.

## Constraints
- Handlers stay thin: parse, call a package, answer JSON. `Contactable` reads the database only, so the list makes no DNS lookup.
- Text from a lead or a file is shown as text.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the Leads list with labels, and of an import answer with a dropped address.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestImportedLeadWithAWebsiteIsSiteCheckedWithNoClick`, and the same for a hand-added lead.
- [ ] `TestALeadWithNoWebsiteIsNotSiteChecked`.
- [ ] `TestLeadsListCarriesEachLeadsContactReason`: a table over the five reasons.
- [ ] `TestImportAnswerNamesEachDroppedAddress`.
- [ ] `TestMovingALeadToQualifiedByHandRecordsTheOwnersVerdict`.
- [ ] A cross-agent test for the routes touched.
- [ ] Vitest: the label for each reason.
- [ ] `make verify` is green.

## References
architecture-r9 §6.3, §6.4 · audit P1-14
