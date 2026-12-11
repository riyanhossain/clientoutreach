---
id: CO-196
title: Nothing sends without a person unless the owner says so
milestone: R9
wave: 55
priority: P0
size: M
area: approval
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-181]
owns: [internal/approval/**, internal/drafting/factcheck*.go, internal/settings/settings*.go, internal/api/approvals*.go, internal/api/settings.go, internal/api/settings_json.go, internal/api/campaigns*.go, web/src/routes/settings/Settings.tsx, web/src/routes/settings/types.ts, web/src/routes/approvals/**, web/src/routes/campaigns/Campaign.tsx, internal/e2e/improve_test.go, internal/e2e/improve_harness_test.go, internal/e2e/pool_test.go, internal/api/costs_test.go, internal/improve/apply_test.go, web/src/routes/settings/Settings.test.tsx]
---

## Context
The owner decided (2026-12-11): when an agent finds a good lead it only drafts, and a person reviews and sends. Today sending begins by itself:
- `approval.promote` (`internal/approval/trust.go`) makes a campaign trusted after 20 sequences in a row approved without an edit;
- from then on `drafting.checkFacts` (`internal/drafting/factcheck.go`) and `approval.approveTrusted` let that campaign's sequences go out with no review;
- the `auto_mode` setting, which looks like the switch for this, is read by nothing.

The owner also wants to keep the option: one setting, per agent, off by default, turned on only by them.

## Target
A setting, `send_without_review`, that gates the one place that approves without the owner (architecture-r9 §8.4).

## Change
1. **The setting.** `send_without_review`, a bool per agent, false by default. Remove the `auto_mode` key and `settings.AutoMode`. Add `settings.Store.SendWithoutReview(ctx) (bool, error)`.
2. **Off:** every sequence and every reply waits in Approvals, whatever the campaign's trust. `approval.approveTrusted` returns without approving, and `drafting.checkFacts` returns false before it calls the model, so no fact-check call is paid for. A campaign still earns and loses trust as today; trust alone sends nothing.
3. **On:** a campaign's sequences go out without review only when the campaign is trusted and the fact check matched every statement, exactly as today. Spot checks continue (invariant 18).
4. **Always:** a reply to someone who wrote in waits for the owner (invariant 17). Every send still goes through `safety.Guard` and every cap.
5. **Turning it on** is `PUT` on the agent's settings by the signed-in owner. It records `settings.changed`. The Settings screen lists, before the owner confirms, the campaigns that have already earned trust and will start at once.
6. **Turning it off** returns every campaign to review all (`approval.ReviewAll`, with a cause of its own), and every step not yet sent whose sequence no person approved goes back to Approvals as a pending item. Say in the PR how such steps are found.
7. **The words.**
   - On the Settings screen, a labelled switch: "Send without my review. Off: every email waits for you in Approvals. On: once a campaign has had 20 sequences in a row approved without an edit, its emails go out without waiting for you. Replies always wait for you."
   - On the Approvals button for a sequence: "Approve all 3 emails", with the line "Email 1 goes at the next free time, email 2 on day 4 and email 3 on day 10, unless they reply or ask to stop." The numbers come from the sequence. Approving a sequence schedules its follow-ups, as today; only the words are new.
   - On a campaign's page, when the campaign is trusted and the setting is off: "Trusted, but every email still waits for you. You can change that in Settings."
8. **The end-to-end tests** that rely on a trusted campaign sending by itself turn the setting on first. Change nothing else in them.

## Interfaces
- **Produces:** the settings key `send_without_review`; `settings.Store.SendWithoutReview`.
- **Removes:** `auto_mode`, `settings.AutoMode`.
- **Consumes:** `approval.Trust`, `approval.ReviewAll`, the existing fact check.
- `internal/settings/defaults.go` is a shared registry: add the new key's case and remove `auto_mode`'s.
- CO-192 adds its own settings route and screen section later, in files of its own.

## Constraints
- Off is the default for every agent, new and existing. Nothing but the owner's own request turns it on: no job, no migration, no import, no suggestion.
- The setting turns no guardrail off (invariant 15). The opt-out line, the do-not-contact lists, the caps, the ceiling, the country rules and the fact check all hold in both positions.
- Untested branches in `approval` are blockers.
- `internal/drafting/drafting*.go` belongs to CO-183. The improve harness passes to CO-183 and then CO-197 after this task merges.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the switch in both positions, the list of campaigns that will start, the Approvals button with its line, and the campaign page's sentence.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestWithTheSettingOffATrustedCampaignsSequenceWaits`: it is pending in Approvals, nothing is scheduled, and the fake model saw no fact-check call.
- [ ] `TestWithTheSettingOnATrustedFactCheckedSequenceGoesOut`.
- [ ] `TestWithTheSettingOnAnUntrustedCampaignStillWaits`, and `TestAFailedFactCheckStillWaits`.
- [ ] `TestRepliesAlwaysWait`: a table over both positions.
- [ ] `TestANewAgentHasItOff`, and `TestNoJobOrRouteButTheOwnersTurnsItOn`.
- [ ] `TestTurningItOffReturnsCampaignsToReviewAll`.
- [ ] `TestTurningItOffPutsUnreviewedUnsentStepsBackInApprovals`: a step a person approved stays scheduled.
- [ ] `TestTurningItOnRecordsSettingsChanged`.
- [ ] `TestSettingsListsTheCampaignsThatWillStart`.
- [ ] A search of the repo finds no reader of `auto_mode`.
- [ ] Vitest: the switch's label and the Approvals line for a three-step and a one-step sequence.
- [ ] `make verify` is green.

## References
architecture-r9 §2 (decisions 6 and 7), §8.4, §12 (R9-6, invariants 15, 17, 18) · architecture-fleet §13.3 (trust)
