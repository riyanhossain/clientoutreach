---
id: CO-182
title: Unattended addresses never become a contact
milestone: R9
wave: 55
priority: P0
size: M
area: leads
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-181]
owns: [internal/leads/**, internal/sitecheck/**, internal/sources/osm/overpass*.go, internal/safety/suppress.go, internal/safety/suppress_test.go]
---

## Context
Today only the domain of a found address is checked (`internal/sitecheck/emails.go`, `keepPublished`). `noreply@`, `abuse@`, `postmaster@`, `privacy@`, `jobs@` and placeholders such as `yourname@gmail.com` get through from the site check, from the map source and from a CSV file. Each is a bounce, a complaint or a wasted place under the ceiling of 20 a day.

## Target
One rule, `leads.IsUnattended`, applied wherever an address enters: the lead store, the site check and the map source (architecture-r9 §6.1).

## Change
1. **`leads.IsUnattended(address string) bool`.** It compares the whole local part, in lower case and without a `+tag`, with a fixed list in code, in three groups:
   - machines: `noreply` and its spellings, `mailer-daemon`, `postmaster`, `hostmaster`, `abuse`, `bounce`, `unsubscribe`, `root`;
   - wrong desks: `privacy`, `dpo`, `gdpr`, `legal`, `compliance`, `security`, `jobs`, `careers`, `recruiting`, `hr`, `press`, `billing`, `invoices`, `accounting`, `webmaster`;
   - placeholders nobody could mistake for a person: `yourname`, `youremail`, `your.email`, `username`, `firstname.lastname`, `john.doe`, `jane.doe`.
   It is an exact match, so `jobson@` passes. You may add words inside a group; you may not add a group.
2. **Never on the list:** `info`, `contact`, `hello`, `office`, `sales`, `admin`, `support`, `enquiries`, `mail`, `team`. They are how a small business publishes its address, and they are what `companies_only` countries require (`safety.roleAddress`, a different list that this task does not touch).
3. **`leads.Upsert`** never stores an unattended address as an email identity. The lead itself is kept, so the site check can still find a better address. A hand-added lead whose only address is unattended gets an error that starts with `email`, which the API already turns into a field error.
4. **`leads.ImportCSV`** imports such a row without the address and adds a row message that names the line and says why.
5. **The site check** drops unattended addresses before it counts its limit of addresses. An address counts as the site's own when it is at the lead's domain or at the domain the site redirected to.
6. **The map source** keeps a tagged address only when it is at the site's own domain or at a free-mail provider, which is the site check's rule. Today it keeps any address that parses (`overpass.go`, about line 115).
7. **`leads.NormalizeEmail`** also refuses what a mail server would refuse: a local part over 64 characters, two dots in a row, a leading or trailing dot in the local part, or characters outside letters, digits and `.!#$%&'*+/=?^_{|}~-`.

## Interfaces
- **Produces:** `leads.IsUnattended`, which CO-183 calls from `campaign.Service.Contactable`.
- **Consumes:** `leads.IsFreeMail`, `leads.NormalizeDomain`.

## Constraints
- The placeholder domains the site check drops (`example.com`, `domain.com`, `email.com`) stay a site-check rule. This repo's fixtures use `@example.com`, and the lead store must keep accepting it.
- The list is a constant in code. It is not a setting, and nothing on a screen edits it.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestIsUnattendedKeepsCompanyAddressesAndDropsMachinesDesksAndPlaceholders`: a table in which `info@`, `sales@`, `admin@`, `support@` and `jobson@` pass, and `noreply@`, `no-reply@`, `jobs@`, `privacy@`, `postmaster@`, `yourname@gmail.com` and `jobs+2026@` do not.
- [ ] `TestUpsertKeepsTheLeadWithoutItsUnattendedAddress`.
- [ ] `TestUpsertStillAcceptsExampleDotComAddresses`.
- [ ] `TestImportCSVSaysWhichAddressItDropped`: the row is imported, and its message names the line.
- [ ] `TestSiteCheckDropsUnattendedAddressesBeforeItsLimit`.
- [ ] `TestSiteCheckKeepsAnAddressAtTheRedirectTargetsDomain`.
- [ ] `TestMapSourceKeepsATaggedAddressOnlyAtTheSitesDomainOrFreeMail`.
- [ ] `TestNormalizeEmailRefusesWhatAMailServerWould`: a table.
- [ ] `make verify` is green.

## References
architecture-r9 §6.1 · audit P0-2 · architecture §9 (invariant 3)
