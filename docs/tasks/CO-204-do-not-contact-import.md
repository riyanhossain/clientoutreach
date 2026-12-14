---
id: CO-204
title: The owner adds addresses and domains to the do-not-contact list
milestone: R10
wave: 61
priority: P0
size: M
area: safety
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-202]
owns: [internal/fleet/suppress.go, internal/fleet/suppress_test.go, internal/api/suppressions*.go, web/src/routes/account/**]
---

## Context
An owner who starts outreach already knows people who must never be written to: existing clients, people who said no before, a competitor. Today the shared do-not-contact list can only be downloaded (`GET /api/suppressions.csv`, CO-187). Nothing but a stop or a bounce adds to it.

The shared list lives in the registry (`internal/fleet`). Each agent's guard asks the registry before every send, and the registry answers `suppressed` for a listed address or for any address at a listed domain (`fleet.Store.check`). So an entry written there binds every agent.

## Target
An install-wide route and a box on the Account screen that add the owner's entries to the shared list (architecture-r10 §5).

## Change
1. **The write.** `(*fleet.Store).Suppress` refuses an `AgentID` that is not well formed, and the owner's import has no agent. Let an empty `AgentID` mean "the owner, for the whole install": the row stores an empty `agent_id`, and `suppression.added` is recorded with no agent, which `recordEvent` already allows. Any non-empty ID must still be well formed. Change nothing else in `Suppress`.
2. **The route.** `POST /api/suppressions` with `{"entries": "<one address or domain per line>", "confirm": true}`, registered in `routes.go` beside the download. The handler is thin: split, validate, call `s.Registry.Suppress` for each valid line with the reason `owner_import`, count.
3. **Each line** is trimmed, and an empty line is skipped. Both `\n` and `\r\n` end a line.
   - A line with an `@` is an address: valid when `leads.NormalizeEmail` returns one.
   - Any other line is a domain: valid when `leads.NormalizeDomain` returns one and it is not a free-mail domain (`fleet.ErrFreeMailDomain`).
   - Anything else is invalid. It is counted and not stored.
4. **Refused whole,** 422 with a field error and nothing added: `confirm` is not true; there is no non-empty line; there are more than 1,000 non-empty lines.
5. **The answer:** `{"added": n, "skipped": n, "invalid": n}`. Skipped is an entry that was already on the list (`Suppress` returns `added == false`).
6. **The screen.** In the "Do-not-contact list" panel of `Account.tsx`, under the download: a labelled textarea ("One email address or domain per line") and a button, "Add to the do-not-contact list". The button opens a confirm dialog (`components/ui/dialog.tsx`): "Add N entries to the do-not-contact list? No agent will ever write to them. Entries are permanent: nobody can remove one." Confirming sends the request with `confirm: true`. The result shows the three counts in a sentence, and the server's field error when the request was refused.

## Interfaces
- **Produces:** `POST /api/suppressions`; the suppression reason `owner_import`.
- **Changes:** `(*fleet.Store).Suppress` takes an empty `AgentID`.
- **Consumes:** `leads.NormalizeEmail`, `leads.NormalizeDomain`, `leads.IsFreeMail`, `s.Registry`.
- CO-211 imports an address and a domain through this route.

## Constraints
- Entries are permanent (invariant 3). This task adds no way to edit or remove one, and no "undo".
- No entry is echoed in the answer, written to a log at any level, or put in an event's detail (architecture-fleet §5). An error names a line's number at most, never its text.
- Only `email` and `domain` entries. No handles.
- An agent can never write an entry with no agent: `fleetclient.Local` fills in its own ID. Pin that with a test; do not change `internal/fleetclient`.
- The server validates. The screen counts lines only to word the dialog.
- A new test helper in `internal/api` has `suppression` in its name, so it cannot clash with another task's in the same package.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the panel, the dialog, the result, and a refusal.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. `@example.com` addresses and example domains only.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestSuppressTakesAnEntryWithNoAgentAsTheOwners`: it is stored, and `suppression.added` is recorded with no agent and no value.
- [ ] `TestSuppressStillRefusesAMalformedAgentID`.
- [ ] `TestAnAgentsClientNeverWritesAnEntryWithNoAgent`.
- [ ] `TestImportAddsAddressesAndDomainsToTheSharedList`: the answer's counts, and the download (`/api/suppressions.csv`) then holds each entry normalised, with the reason `owner_import`.
- [ ] `TestImportCountsWhatWasAlreadyThereAsSkipped`, and `TestImportCountsInvalidLinesAndStoresNoneOfThem`: a table with a bare word, an address with no domain, `gmail.com`, and a line of spaces.
- [ ] `TestImportIsRefusedWithoutConfirm`, `TestImportIsRefusedWhenEmpty` and `TestImportRefusesMoreThan1000Lines`: each answers 422 and adds nothing; 1,000 lines are accepted.
- [ ] `TestImportNeedsASession`: 401 without one.
- [ ] `TestAnImportedAddressIsRefusedForEveryAgent`: after the import, `Registry.Check` answers `suppressed` for two different agents, for the address and for another address at an imported domain.
- [ ] `TestImportEchoesAndLogsNoEntry`: the answer's body and the captured log hold none of the entries.
- [ ] Vitest: the dialog names the number of lines and says entries are permanent; nothing is sent until it is confirmed; the result shows the three counts.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 2), §5, §11 (invariant 3) · architecture-fleet §5, §6 · architecture-r9 §9.3 · CO-187
