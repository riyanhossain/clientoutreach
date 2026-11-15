---
id: CO-004
title: Settings, owner profile and countries
milestone: R0
wave: 2
priority: P0
size: M
area: settings
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-002]
owns: [internal/settings/**]
---

## Context
Caps, working hours, the model budget, per-task models, the owner profile and the 35 target countries are all settings the owner edits in the dashboard. This package gives every other package typed access with safe defaults. Read [architecture §7](../architecture.md#7-settings-keys-and-defaults), [§3.1 `settings`](../architecture.md#31-exported-interfaces) and [PRD §5.1](../PRD.md#51-who-to-target).

## Target
`internal/settings/settings.go`, `internal/settings/defaults.go`, `internal/settings/profile.go`, `internal/settings/countries.go`, `internal/settings/countries_seed.go`.

## Change
1. **`Get` / `Set`.** `Get` decodes the stored JSON into `dest`; when the key has no row it decodes the default from §7; an unknown key (not in §7) returns an error. `Set` validates the value by round-tripping it through the key's Go type, then upserts with `updated_at`.
2. **Typed helpers**, each reading through `Get`: `Paused`, `WorkingHours`, `CapFor`, `AutoMode`, `ModelFor`, `DailyBudgetMicros`.
   - `CapFor` returns 0 for a channel/action pair with no cap entry (nothing may be sent).
   - `ModelFor` returns `ErrNoModel` when the task has no model set.
   - `WorkingHours` validates: `StartHour < EndHour`, both in 0–24, at least one weekday, and a timezone `time.LoadLocation` accepts (`"Local"` allowed).
3. **Owner profile.** `Profile` and `SetProfile` over the `owner_profile` key. Add `func (p OwnerProfile) Missing() []string` listing which of `Name`, `BusinessName`, `BusinessAddress`, `Services` are empty; an empty result means the profile is complete enough to draft from.
4. **Countries.** `Countries` (ordered by tier, then name), `Country`, `SetCountryEmailMode`.
   - `SetCountryEmailMode` rejects an unknown code or mode. Changing a mode away from `off` requires a non-empty `note`; it sets `verified_at` to now.
5. **Seed.** `countries_seed.go` holds the 35 countries and `SeedCountries` inserts only rows that are missing, never changing an existing row.

   | Tier | Codes | Mode |
   |---|---|---|
   | 1 | `US` | `on` |
   | 1 | `CA`, `AU`, `NZ` | `published_only` |
   | 1 | `GB`, `IE`, `NL`, `SE`, `DK`, `NO`, `FI`, `CH` | `off` |
   | 2 | `DE`, `FR`, `IT`, `ES`, `BE`, `AT`, `PL`, `PT`, `LU` | `off` |
   | 3 | `CZ`, `RO`, `GR`, `HU`, `SK`, `BG`, `HR`, `SI`, `LT`, `LV`, `EE`, `CY`, `MT`, `IS` | `off` |

## Interfaces
- **Consumes:** `*sql.DB`, the `settings` and `countries` tables.
- **Produces:** everything under `// settings` in architecture §3.1, plus `OwnerProfile.Missing`, `settings.ErrNoModel`, `PortfolioItem{Title, URL, Summary string}` and `PriceRange{Service string; From, To int; Currency string}`.

## Constraints
- Defaults are exactly the values in architecture §7.
- This package does not write to the action log; the dashboard handlers record `settings.changed`.
- No secrets are stored in settings. API keys and passwords stay in `secrets.env`.

## Ownership
May edit `internal/settings/**`. CO-025 later edits `countries_seed.go` only.

## Acceptance
- [ ] `TestGetReturnsDefaultWhenUnset` for every key in §7, comparing against the documented default.
- [ ] `TestGetRejectsUnknownKey`; `TestSetRejectsWrongType` (a string for `caps`).
- [ ] `TestCapForDefaults`: `email/first_contact` is 20, `email/follow_up` 40, `email/reply` 40, `email/post` 0.
- [ ] `TestModelForUnsetReturnsErrNoModel`.
- [ ] `TestWorkingHoursValidation`: rejects `StartHour 18, EndHour 9` and an unknown timezone.
- [ ] `TestProfileMissing`: an empty profile reports all four fields; a complete one reports none.
- [ ] `TestSeedCountriesInsertsThirtyFive`: 35 rows, tiers and modes as the table above.
- [ ] `TestSeedCountriesKeepsOwnerChanges`: after `SetCountryEmailMode("IE", "on", "checked")`, a second `SeedCountries` leaves `IE` as `on`.
- [ ] `TestSetCountryEmailModeRequiresNoteWhenLeavingOff`.

## References
[architecture §7](../architecture.md#7-settings-keys-and-defaults) · [PRD §5.1, §5.8](../PRD.md#51-who-to-target)
