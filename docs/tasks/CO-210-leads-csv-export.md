---
id: CO-210
title: The Leads list downloads as a CSV file
milestone: R10
wave: 62
priority: P1
size: S
area: leads
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-203]
owns: [internal/api/leads_export.go, internal/api/leads_export_test.go, web/src/routes/leads/Leads.tsx]
---

## Context
The owner can import leads from a CSV file and cannot take them out again. Someone who wants to call the week's positive leads, or hand a list to a colleague, has to copy it from the screen 50 at a time.

What exists:
- `listLeads` (`internal/api/leads.go`) reads the filters `q`, `stage`, `segment` and `country` into a `leads.Filter` and answers one page;
- `leads.Service.List` returns at most 500 leads a call (`maxListLimit`), with `Offset`;
- the do-not-contact download (`internal/api/suppressions.go`) is the pattern for a file answer: built in full first, `Cache-Control: no-store`, a download file name;
- `fleet.asText` keeps a spreadsheet from running a cell as a formula. It is not exported.

## Target
`GET /api/agents/{id}/leads.csv` answers every lead that matches the Leads list's current filter, and the Leads screen has a button for it (architecture-r10 §9.3).

## Change
1. **The route,** in a new file, `internal/api/leads_export.go`, registered in `routes.go` behind `s.agent` like the list. It takes the same four filters as `listLeads` and ignores `page`: it answers every matching lead, newest first, reading `leads.Service.List` 500 at a time.
2. **The columns,** in this order, with this header row: `name`, `domain`, `email`, `city`, `country`, `stage`, `score`, `verdict`, `last_contacted`.
   - `email`: the lead's email identities, separated by "; ".
   - `stage`: the stage's value, such as `call_booked`.
   - `score`: empty until the lead is scored, as the list shows it.
   - `verdict`: the latest verdict (`verify.Service.Latest`): `verified`, `unsure`, `reject`, or empty.
   - `last_contacted`: when the lead's newest outbound message was sent, in RFC 3339, or empty.
3. **The answer.** Built in full first, so a failure still answers a clean 500. `Content-Type: text/csv; charset=utf-8`, `Cache-Control: no-store`, and `Content-Disposition: attachment; filename="leads.csv"`.
4. **Cells from outside are text.** A cell that starts with `=`, `+`, `-`, `@`, a tab or a carriage return gets a leading apostrophe, as the do-not-contact file's cells do. Write the few lines next to their only caller; do not export `fleet.asText`.
5. **The screen.** A "Download" button in the Leads list's toolbar: a link to `leads.csv` with the filters that are applied now, built from the same values the list request uses.

## Interfaces
- **Produces:** `GET /api/agents/{id}/leads.csv`.
- **Consumes:** `leads.Service.List`, `.Identities`, `verify.Service.Latest`, and a read-only query for the last sent message.
- CO-211 downloads the file with a stage filter.

## Constraints
- Behind the session gate and inside the agent: the route goes through `s.agent`, so one agent's file never holds another's leads.
- The file holds people's addresses, so the browser keeps no copy (`no-store`) and nothing from it is logged.
- Read-only. No SQL in the handler beyond the one read for the last sent message (coding-standards §7).
- The agent's ID in the link comes from `agentOf(location.pathname)`, as on the rest of the screen (coding-standards §10).
- No new column, no choice of columns, no other format.
- `internal/api/leads.go`, `leads_test.go` and `leads_fixture_test.go` are not in `owns`. A new test helper has `export` in its name, so it cannot clash with another task's in the same package.
- `Leads.tsx` is 339 lines and must stay under 400.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the toolbar with the button.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. `@example.com` addresses and example domains only.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestLeadsCSVHoldsTheHeaderAndEveryColumn`: a scored, verified lead with two addresses and a sent email, and a lead with none of those.
- [ ] `TestLeadsCSVFollowsTheListsFilters`: a table over `q`, `stage`, `segment` and `country`; each file holds exactly the leads the list holds for the same filter.
- [ ] `TestLeadsCSVHoldsEveryMatchNotOnePage`: 501 leads give 501 rows.
- [ ] `TestLeadsCSVNeedsASessionAndIsNotStored`: 401 without one; `Cache-Control: no-store`, the content type and the file name with one.
- [ ] `TestLeadsCSVStaysInItsAgent`.
- [ ] `TestACellThatLooksLikeAFormulaIsWrittenAsText`: a lead named `=HYPERLINK(...)`.
- [ ] Vitest or a screenshot: the link carries the filters that are applied.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 8), §9.3 · architecture-r9 §9.3 · architecture-web §7 · CO-187
