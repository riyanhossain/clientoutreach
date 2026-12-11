---
id: CO-198
title: Verdicts on screen, and the owner decides the unsure ones
milestone: R9
wave: 58
priority: P0
size: M
area: webapp
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-183, CO-197]
owns: [internal/api/leads_detail*.go, internal/api/leads_actions*.go, internal/api/leads_verdict*.go, internal/api/needs*.go, web/src/routes/leads/Lead.tsx, web/src/routes/leads/LeadActions*.tsx, web/src/routes/leads/LeadVerdict*.tsx, web/src/routes/needs/**]
---

## Context
CO-197 gives every lead a verdict. A lead it is unsure about is not drafted, so it waits for the owner. The owner needs to see the verdict, the reason and the sources, and to decide.

## Target
The verdict on the lead page, the unsure leads in Needs you, and one route for the owner's decision (architecture-r9 §6.4).

## Change
1. **The lead page** (`GET /api/agents/{id}/leads/{lid}`) carries the lead's newest verdict: `verdict`, `decided_by`, `reason`, `checked_at`, and its sources as a list of titles and addresses. It also carries `campaign.Service.Contactable`'s answer with a sentence for each reason, for example "Its domain has no mail server."
2. **On screen:** a "Verification" section on the lead page with a status pill (Verified, To check, Rejected), the reason, and the sources as links that open in a new tab. Everything from a page or a search result is shown as text.
3. **The owner decides.** `POST /api/agents/{id}/leads/{lid}/verdict` with `{"verdict": "verified" | "reject", "note": "..."}` calls `verify.Decide`. On the page these are two buttons on an unsure lead: "It's real" and "Skip it". "It's real" is the page's one primary button while the lead is unsure.
4. **Needs you** lists the unsure leads of each agent as one kind of need, "Leads to check", with a count and a link to each lead. An empty list stays `[]` (CO-181).
5. A rejected lead shows its reason and a way back: the owner can still press "It's real".

## Interfaces
- **Consumes:** `verify.Service.Latest` and `.Decide` (CO-197), through `app.Services`; `campaign.Service.Contactable` (CO-183).
- **Produces:** the route `POST /api/agents/{id}/leads/{lid}/verdict`; the `verification` and `contact` objects in the lead JSON; the "Leads to check" need.
- The Leads list and `internal/api/leads.go` belong to CO-191.

## Constraints
- The owner's decision is the only thing that turns an unsure or rejected lead into a verified one. No job or other route does.
- The agent ID comes from `agentOf`, and the lead ID must be a whole number (coding standards §10).
- Source addresses come from the web. Render them as text and as `href` only when they are `http` or `https`, with `rel="noopener noreferrer"`. Never `dangerouslySetInnerHTML`.
- Tokens, not values; one primary button on the page.
- Screens: screenshots at 1440 px (light and dark) and 390 px of a verified, an unsure and a rejected lead, and of Needs you with leads to check.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestLeadPageCarriesItsVerdictReasonAndSources`.
- [ ] `TestOwnersItsRealQualifiesAnUnsureLead`, and the lead is enrolled by the next enrol run.
- [ ] `TestOwnersSkipItDisqualifiesTheLead`.
- [ ] `TestVerdictRouteRefusesAnUnknownVerdict`: 422.
- [ ] `TestNeedsListsUnsureLeads`, and `[]` when there are none.
- [ ] `TestLeadPageCarriesItsContactReason`.
- [ ] A cross-agent test for the route.
- [ ] Vitest: the pill and buttons for each verdict, and a source with a `javascript:` address rendered as plain text.
- [ ] `make verify` is green.

## References
architecture-r9 §6.2, §6.4, §12 (R9-7) · coding standards §10
