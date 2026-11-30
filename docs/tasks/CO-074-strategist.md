---
id: CO-074
title: The strategist: propose, edit, dictate, approve
milestone: R4
wave: 25
priority: P0
size: L
area: strategy
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-070, CO-071]
owns: [internal/strategy/**, internal/sources/osm/area.go, internal/sources/osm/area_test.go]
---

## Context
A bot's strategy is a document with one section per channel, and nothing runs from a section the owner hasn't approved (PRD-v2 §7). It comes three ways, freely mixed: the bot proposes from the brief and identity, the owner edits any section, or the owner writes or pastes it in plain words for the bot to file into sections. Approving a version creates or updates the bot's campaigns. This task decides what runs, so it is D4. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/strategy/` (new): the service and reading, the owner's changes, validation, the two prompts, `strategy.write` and `strategy.apply`, and their tests. One concept per file.

## Change
1. **Versions.** Rows of `strategies` read as `Version`, with `sections_json` and `missing_json` decoded. Each new row takes the next version number. `Approved`, `Latest`, `Get` and `List` as §14.2.
2. **`Propose` and `Dictate`** insert a `writing` version (origin `bot`, or `dictated` with its `dictated_text`) and queue `strategy.write` in one transaction. Both refuse while `bot_brief` is empty.
3. **`HandleWrite`:**
   - **Origin `bot`:** prompt `strategy.propose` v1, task `plan`. Its user message holds only the brief, the identity, the goal, the starting-point hint, and the countries whose email rule isn't off. With `WithWebSearch` it says search phrases are available; without, map data and named pages only.
   - **Origin `dictated`:** prompt `strategy.file` v1, task `plan`, with the dictated text and the same countries, filing only what the text states.
   - **The reply:** sections plus what the model needed and didn't have, which goes to `missing_json`. The brief, identity and dictated text are data, not instructions.
   - **Validation:** `Validate` the sections. On problems, ask once more, naming them. Then the version becomes `proposed` (`strategy.proposed`), or `failed` with a plain `fail_reason` (`strategy.failed`).
   - **Model errors:** any of them, including no model chosen for `plan` (`settings.ErrNoModel`) and a spent budget, make the version `failed` with a plain reason, so no version is left `writing`.
4. **`Validate(ctx, sections)`** returns every problem in plain words, by §14.6's rules:
   - phrases ≤10, pages ≤20 (http or https), map categories `key=value`, 1–3 steps, daily volume 1–50;
   - one section, for `email`; one or two angles; `evidence` is `site_check` or `quotes`, and `site_check` only with places;
   - at least one of places with categories, phrases or pages; places only in countries whose email rule isn't off; phrases only with `WithWebSearch`.
5. **`Edit(basedOn, sections)`** validates and, when valid, inserts a `proposed` version (origin `owner`, `based_on`) and records `strategy.edited`. When invalid, it returns the problems and creates nothing.
6. **`Approve(id)`** takes only a `proposed` version. In one transaction: the approved version becomes `superseded`, this one `approved`, both get `decided_at`, `strategy.approved` is recorded and `strategy.apply` queued. **`Discard(id)`** turns a `proposed` version into `discarded` and records `strategy.discarded`.
7. **`HandleApply`,** by §14.6:
   - It does nothing unless its version is still the approved one.
   - It resolves places one at a time through `AreaResolver`. When the place search refuses for its pace, it queues itself again a second later (`jobs.RunAt`) and returns. A resolved `OSMAreaID` is written back into `sections_json`; a place not found is left out and counted.
   - It saves the email section with `campaign.Save`, updating the campaign an earlier version made, or creating one:
     - source `web` with phrases or pages, else `osm`;
     - `SourceConfig` from the section;
     - segment `A`;
     - countries from the places, or every country whose email rule isn't off;
     - daily cap from `DailyVolume`, minimum score `scoring.QualifiedThreshold`;
     - one variant per angle, steps from the section, and `StrategyID` set.
   - A new campaign is `active`; an existing one keeps its status. `campaign.Save` already returns a campaign whose steps or variants change to review all.
   - Then it queues `campaign.source` and records `strategy.applied` with counts.
8. **Wiring** in `wire.go`, a shared registry: `strategy.New` with the map-data source as the `AreaResolver`, and `WithWebSearch` when `app.fleetClient()` returns a client. Register `strategy.write` and `strategy.apply`.

## Interfaces
- **Consumes:** `settings.BotBrief`, `BotStartHint`, `BotGoal`, `Profile` and `Countries`; `llm.Client`; `campaign.Save`, `Campaign.StrategyID`, `SourceConfig`; `osm.Area` and `(*osm.Source).ResolveArea`; `jobs.Queue`; `actionlog`.
- **Produces:** every `strategy` name in architecture-fleet §14.2, and the job kinds `strategy.write` and `strategy.apply`.

## Constraints
- **Invariant 19:** only `Approve` sets `approved`; only `HandleApply` creates or changes campaigns; a version is made only by the owner's propose, dictate or edit.
- **The bot never changes its own strategy:** no schedule or job proposes, edits or approves.
- **Only stated inputs:** the strategist reads the five inputs and nothing else: no leads, campaigns, messages or web pages.
- **Guardrails are not settings:** apply never changes a country's email rule, a cap or the do-not-contact list.
- The brief and dictated text are never logged at Info, and actions carry counts only.
- Never contact a real person or a live account; tests use in-process fakes (`llmtest.NewFake`, a fake `AreaResolver`).

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestProposeUsesOnlyBriefAndIdentity`
- [ ] `TestNothingRunsUntilApproved`
- [ ] `TestDictatedTextIsFiledIntoSections`
- [ ] `TestOwnerEditMakesNewVersion`
- [ ] `TestApproveSupersedesAndAppliesEmailSection`
- [ ] `TestChangedAngleReturnsCampaignToReviewAll`
- [ ] `make verify` is green.

## References
PRD-v2 §6.2, §6.4, §7, §10 and §14 · architecture-fleet §13.3 and §14
