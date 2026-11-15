---
id: CO-025
title: Country email rules
milestone: R1
wave: 3
priority: P0
size: M
area: compliance
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-004]
owns: [docs/compliance/**, internal/settings/countries_seed.go, internal/settings/countries.go, internal/settings/countries_test.go, internal/settings/countries_seed_test.go, internal/web/settings_countries_test.go]
---

## Context
Cold email to businesses is allowed in some target countries, allowed only to companies in others, and requires prior consent in others. The PRD keeps cold email **off** in all 31 European countries until each country's rule has been checked against an official source ([PRD §5.1](../PRD.md#51-who-to-target), [§10](../PRD.md#10-risks)). This task does that check and sets each country's starting mode. A wrong mode here means emailing people the law says not to, so the default when unsure is `off`.

## Target
`docs/compliance/email-rules.md`, `internal/settings/countries_seed.go`.

## Change
1. **Research all 35 countries** using web search and by reading the sources themselves. For each, find the rule on unsolicited commercial email sent to businesses.
   - A mode other than `off` must be supported by a **primary source**: the statute, or guidance published by the country's regulator. Secondary sources (law-firm articles, vendor blogs) may help you find the primary source but never justify a mode on their own.
   - If the primary source is not in English, quote the relevant passage in the original and give your translation.
   - If you cannot find or cannot confidently read a primary source, the mode is `off`.
2. **`docs/compliance/email-rules.md`.** Start with a short statement that this is the builder's reading of public sources, checked on the stated date, and is not legal advice. Then one section per country, in tier order, with:
   - the rule in two or three plain sentences;
   - who it covers: companies, sole traders and partnerships, named individuals at a company;
   - what every message must contain;
   - the primary source: title, URL, and the date you read it;
   - the resulting mode and the reasoning in one sentence.

   End with a summary table: country, mode, source.
3. **Choosing the mode.**
   - `on`: unsolicited business email is allowed on an opt-out basis to any business address.
   - `published_only`: allowed when the address was published by the business itself and the message relates to its business.
   - `companies_only`: allowed to incorporated companies but not to sole traders, partnerships or individuals.
   - `off`: prior consent is required, or the rule is unclear.
4. **`countries_seed.go`.** Set each country's mode to match the document and put a one-line note with the document anchor in each row whose mode is not `off`. Tiers and the list of 35 do not change.
5. **Confirm or correct the four non-European defaults** (US `on`; CA, AU, NZ `published_only`) by the same standard, and say in the PR whether any changed.
6. **Review the `companies_only` rule** in CO-012 (role addresses at the business's own domain). If the sources show it is too loose or too strict for a country you set to `companies_only`, do not change code: describe the gap in the PR for the PM to turn into a follow-up.

## Interfaces
- **Consumes:** `settings.Country`, `settings.EmailMode`, the seed list from CO-004.
- **Produces:** the reviewed seed and the compliance document. The owner can still change any mode in Settings.

## Constraints
- No mode is raised from `off` on the strength of a secondary source.
- Do not contact any regulator, sign up for anything, or use a paid source.
- Existing databases are not changed by a new seed (`SeedCountries` inserts missing rows only); say so in the document, with the instruction to change modes in Settings.

## Ownership
May edit `docs/compliance/**` and `internal/settings/countries_seed.go`. In `internal/settings/countries_test.go` and `internal/web/settings_countries_test.go`, change only what assumed the CO-004 seed: the expected modes in `TestSeedCountriesInsertsThirtyFive`, a country used as an always-`off` example (use one that stays `off`), and the "on in N of 35" count (PM decision, 2026-11-16). Add new tests in `internal/settings/countries_seed_test.go`. In `internal/settings/countries.go`, change only the `SeedCountries` insert so it stores each row's note instead of an empty string (PM decision, 2026-11-16: seed notes must reach the database).

## Acceptance
- [ ] `docs/compliance/email-rules.md` has a section for each of the 35 countries and a summary table.
- [ ] Every country whose mode is not `off` cites a primary source with a URL and a date read.
- [ ] `TestSeedCountriesInsertsThirtyFive` passes, with its expected modes matching the reviewed seed; the 35 codes and their tiers are unchanged.
- [ ] `TestNonOffEuropeanCountriesHaveANote`: every seeded European row with a mode other than `off` has a non-empty note.
- [ ] `TestSeedModesMatchComplianceDocument`: the test reads the summary table from the document and compares it with the seed.
- [ ] The PR description lists the countries whose mode changed from the CO-004 defaults, and any `companies_only` gap found.

## References
[PRD §5.1, §10](../PRD.md#51-who-to-target) · [CO-004](./CO-004-settings.md) · [CO-012](./CO-012-safety.md)
