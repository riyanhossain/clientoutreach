---
id: CO-048
title: companies_only sends only to a lead that is clearly a company
milestone: R3
wave: 17
priority: P1
size: M
area: safety
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-039]
owns: [internal/safety/guard.go, internal/safety/guard_test.go, internal/safety/legalform.go, internal/safety/legalform_test.go, internal/settings/countries_seed.go, internal/settings/countries_seed_test.go, docs/compliance/email-rules.md]
---

## Context
Follow-up #61, from CO-025. In GB, SE, NO, FI, FR and HR, the law allows business email to **companies** without consent, but **sole traders** count as natural persons and need prior consent. The guard's `companies_only` rule today checks only that the address is a role address (`info@`, `sales@` …) at the business's own domain, and that can't tell a sole trader from a company. So those six countries are seeded `off`.

## Target
The guard's `companies_only` branch, a legal-form check next to it, and the compliance record.

## Change
1. **Evidence of a company.** `companies_only` also requires the lead's `Name` to carry a legal form that, in that country, only a company (a legal person) can have. Examples: `Ltd`, `Limited`, `PLC` and `LLP` (GB); `AB` (SE); `AS` and `ASA` (NO); `Oy` and `Oyj` (FI); `SAS`, `SASU`, `SARL`, `EURL` and `SA` (FR); `d.o.o.`, `j.d.o.o.` and `d.d.` (HR).
   - Match whole words, ignoring case and trailing punctuation.
   - Lists are per country: a form valid in one country doesn't count in another.
2. **No marker, no send.** A lead without a matching marker is refused with the existing `country_mode` reason, so the sequence ends its enrolment as it does today.
3. **Cite the source.** Check each country's list against an official source (company registry or legislation) and record it in `docs/compliance/email-rules.md`, as CO-025 did for the modes. If a form's status is unclear (for example, one also open to sole traders), leave it out.
4. **Seeds stay `off`.** Don't change any country's seeded mode. Update the six notes in `countries_seed.go` so they say the guard now requires a legal-form marker, and that the owner may switch the country to `companies_only` after reading its section.

## Interfaces
- **Consumes:** `leads.Lead.Name`, the country's mode.
- **Produces:** the legal-form check (unexported) and the updated compliance record.

## Constraints
- **The owner's decision stands:** European cold email stays off until the owner switches a country on. This task makes `companies_only` safe to switch on; it switches nothing on.
- Never weaken a check: the existing role-address and own-domain rules still apply as well.
- Every new branch in `safety` is tested, including each country's list and a near miss for each (for example `Ltd` in an FR lead, or `AB` inside a word).

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] `TestCompaniesOnlyRequiresLegalForm`: a table per country covering company form allowed, no form refused, another country's form refused, and the form inside a word refused.
- [ ] `TestCompaniesOnlyStillRequiresRoleAddressAtOwnDomain`.
- [ ] `TestSeedsKeepEuropeOff`: the six countries are still seeded `off`.
- [ ] `docs/compliance/email-rules.md` cites an official source for each country's list.
- [ ] `make verify` is green.

## References
Follow-up #61 · CO-025 · CO-012 · `docs/compliance/email-rules.md`.
