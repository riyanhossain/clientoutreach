---
id: CO-080
title: Brief, Strategy and evidence on screen
milestone: R4
wave: 26
priority: P0
size: M
area: web
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-072, CO-074]
owns: [internal/web/brief*.go, internal/web/strategy*.go, internal/web/leads_detail*.go, internal/web/templates/brief/**, internal/web/templates/strategy/**, internal/web/templates/leads/detail.html, internal/web/campaigns*.go]
---

## Context
PRD-v2 §13.3 adds the Brief and Strategy screens to every bot, and §8 asks for each lead's evidence to be shown. The owner writes the brief, asks for a proposal or writes one, edits it, and approves it; nothing runs until they do (invariant 19). The designs are CO-072's. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/web/brief.go`, `internal/web/strategy.go`, `internal/web/leads_detail.go`, `internal/web/templates/brief/`, `internal/web/templates/strategy/`, `internal/web/templates/leads/detail.html`, and their tests.

## Change
1. **Brief** (`GET` and `POST /brief`, `brief.html`): the brief, saved with `SetBotBrief` and its `settings.changed` action in one transaction; the starting point's hint, read only; a link to the identity. A navigation entry in `nav.go`.
2. **Strategy** (`GET /strategy`, `strategy.html`):
   - The newest version that isn't approved (being written, proposed or failed) beside the approved one, with the missing facts.
   - Approve, Discard and Edit; "Propose a strategy"; the box to write or paste a strategy; and the history of superseded and discarded versions.
   - With no brief, it sends the owner to Brief first.
   - A bot without web search says so and offers no phrases.
3. **One version** (`GET /strategy/{id}`): its sections, and from Edit the form of `strategy-edit.html` on the same route with `?edit=1`. `POST /strategy/{id}/edit` calls `strategy.Edit`; any problems re-render the form with each beside its field.
4. **The owner's decisions:** `POST /strategy/propose`, `/strategy/dictate`, `/strategy/{id}/approve` and `/strategy/{id}/discard` call `Propose`, `Dictate`, `Approve` and `Discard`, then redirect (303) to `/strategy`.
5. **Lead detail:** each quote from `evidence.ForLead`, with what it bears on and a link to its page. The site-check card stays for leads checked that way.
6. **`Deps.Strategy`** in `routes.go`, and the routes there; set it on `wire.go`'s `web.New` line. All three files are shared registries.
7. **Editing a campaign keeps what its form doesn't show** (found in CO-070, PR #305). Today `campaigns_form.go` rebuilds the campaign from the form alone, so saving one the strategist created would clear `StrategyID` and turn a `web` or quotes campaign into `osm` or `manual`. On edit, carry the stored campaign's `StrategyID`, and a `Source` the form doesn't offer with its `SourceConfig`, into the save.

## Interfaces
- **Consumes:** `strategy.Service` (`Approved`, `Latest`, `Get`, `List`, `Propose`, `Dictate`, `Edit`, `Approve`, `Discard`), `settings.BotBrief`, `SetBotBrief`, `BotStartHint`, `evidence.ForLead`, `web.Gate`.
- **Produces:** `web.Deps.Strategy`, and the routes in architecture-fleet §14.4.

## Constraints
- Handlers are thin: parse, call `strategy` or `settings`, render. No SQL here beyond read-only dashboard queries.
- Every `POST` passes the gate; approving needs the owner's `POST`, never a `GET`.
- Never `template.HTML` on the brief, a quote, dictated text or anything the model wrote.
- A link to a lead's page opens in a new tab with `rel="noopener noreferrer"`.
- Plain words; no job kinds, statuses or file paths on screen.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestBriefScreenSavesBrief`
- [ ] `TestStrategyShowsProposedBesideApproved`
- [ ] `TestApproveNeedsOwnerPost`
- [ ] `TestDictateQueuesFiling`
- [ ] `TestLeadPageShowsQuotesWithLinks`
- [ ] `TestCampaignEditKeepsStrategyAndSource`
- [ ] Screenshots in light and dark, beside the design
- [ ] `make verify` is green.

## References
PRD-v2 §6.2, §7, §8 and §13.3 · architecture §8 · architecture-fleet §10 (invariant 14) and §14 · `design/README.md`
