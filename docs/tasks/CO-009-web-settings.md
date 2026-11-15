---
id: CO-009
title: Settings, profile and country screens
milestone: R0
wave: 6
priority: P1
size: M
area: web
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-008, CO-028]
owns: [internal/web/settings*.go, internal/web/templates/settings/**]
---

## Context
The owner sets caps, working hours, the model budget, a model per task, their profile, and each country's email mode from the dashboard. The bot may state facts only from the owner profile ([PRD §5.7](../PRD.md#57-what-the-bot-may-say)), so the profile screen is where that source of truth is edited. Read [architecture §7](../architecture.md#7-settings-keys-and-defaults) and [§8](../architecture.md#8-web).

## Target
`internal/web/settings.go`, `internal/web/settings_profile.go`, `internal/web/settings_countries.go`, `internal/web/templates/settings/`.

## Change
1. **`GET /settings`, `POST /settings`.** A form for: working hours (timezone, start hour, end hour, weekdays), caps (one row per channel/action), the email ramp (start per day, end per day, days), the daily model budget in dollars, a model id per task (`score`, `classify`, `extract`, `draft`, `reply`, `review`), and the follow-up delay in days. `auto_mode` is shown read-only with the note that every action currently needs approval.
2. **`GET /settings/profile`, `POST /settings/profile`.** A form for every `OwnerProfile` field, with repeatable rows for services, technologies, portfolio items, price ranges and tone examples. The page shows `OwnerProfile.Missing()` as a checklist at the top.
3. **`GET /settings/countries`, `POST /settings/countries/{code}`.** The 35 countries grouped by tier, each with its email mode, note and the date it was verified. Changing a mode away from `off` requires a note; the form says the note should name the official source.
4. **Saving.** Each `POST` validates through the `settings` package. On an error, re-render the form with the entered values and the message next to the field. On success, record `settings.changed` with the key in `Detail` (for the profile, the key only, never its contents), in the same `store.InTx` as the change, using `Settings.WithTx(tx)` and `actionlog.RecordTx` (CO-028). Then redirect back.
5. **Navigation.** Append a Settings entry to `nav.go` and the routes to `routes.go`.

## Interfaces
- **Consumes:** `settings.Store` (all of it), `actionlog.Log`, `render` and the base template from CO-008.
- **Produces:** the routes in architecture §8 under Settings.

## Constraints
- **Match the approved design:** `settings.html`, `settings-profile.html` and `settings-countries.html` in `design/out/` ([design README](../../design/README.md)). Layout, wording, the sequence strip and the tokens come from there. Where the design and this task's Acceptance differ, Acceptance wins; say so in the PR.
- A model id is free text; do not validate it against a list.
- Never echo secrets: this screen has no field for API keys or passwords, and says where they live (`secrets.env`).
- Every `POST` passes the origin check.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `TestSettingsFormShowsDefaults`.
- [ ] `TestSavingCapsPersistsAndRecordsAction`.
- [ ] `TestInvalidWorkingHoursReRendersWithMessage`: start 18, end 9 → 200 with the error text and the entered values, nothing saved.
- [ ] `TestProfileSaveRoundTrip`: repeatable rows survive a save and reload.
- [ ] `TestProfileActionDoesNotContainProfileContents`.
- [ ] `TestCountryModeChangeRequiresNote`; `TestCountryModeChangeSetsVerifiedAt`.
- [ ] `TestProfileTextIsEscaped`: a service named `<b>x</b>` renders escaped.
- [ ] Screenshots of the three screens, light and dark, in the PR, each beside its design file.

## References
[architecture §7, §8](../architecture.md#7-settings-keys-and-defaults) · [PRD §5.7](../PRD.md#57-what-the-bot-may-say)
