---
id: CO-203
title: A stage change by the owner stops the lead's follow-ups
milestone: R10
wave: 61
priority: P0
size: S
area: api
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-202]
owns: [internal/api/leads.go, internal/api/leads_stage.go, internal/api/leads_stage_test.go, web/src/routes/leads/Lead.tsx]
---

## Context
The owner works a lead by hand and moves it to Won, Lost or Replied on the lead page. Today that changes the stage and nothing else:
- `setStage` (`internal/api/leads.go`) calls only `svc.Leads.SetStage`, and `svc.Verify.Decide` for Qualified;
- `campaign.StopForLead` (`internal/campaign/enroll.go`) is called only from `internal/inbox`.

So emails 2 and 3 still go out to a lead the owner has already won, lost or answered.

## Target
The stage route stops the lead's enrolments when the owner moves the lead to a stage where follow-ups make no sense (architecture-r10 §4).

## Change
1. **Move `setStage` and `stageInput` into a new file, `internal/api/leads_stage.go`.** `leads.go` is 392 lines and must stay under 400. Move them unchanged first, then make the change below.
2. **Stop, then move.** When `to` is `replied`, `positive`, `call_booked`, `won`, `lost`, `disqualified` or `do_not_contact`, call `svc.Campaigns.StopForLead(ctx, id, "owner_stage")` before `svc.Leads.SetStage`. That is every stage in `internal/leads/stage.go` except `found`, `qualified` and `contacted`. The order is the inbox's (`inbox.reply`): stop first, so a failure in between leaves nothing planned.
3. **Nothing else changes.** A move to `found`, `qualified` or `contacted` stops nothing. The route's answers are as today: 422 for an illegal move, 404 for no such lead, and the owner's verdict for Qualified.
4. **The words.** The Stage panel on the lead page (`StageForm` in `Lead.tsx`) gains one sentence under the form: "Moving a lead to Replied or later, or to Lost or Disqualified, cancels its planned follow-ups. It does not add the lead to the do-not-contact list."

## Interfaces
- **Consumes:** `campaign.Service.StopForLead`, `leads.Service.SetStage`.
- **Produces:** the stop reason `owner_stage` on `enrollments.stop_reason` and on `enrollment.stopped`.
- CO-209 edits `Lead.tsx` after this task merges. Keep the change to the Stage panel.

## Constraints
- It is not a suppression. This task adds nothing to any do-not-contact list, and calls neither `inbox.StopContact` nor `Guard.Suppress`.
- A sent message stays sent. Only `draft`, `approved` and `scheduled` messages are cancelled, which is what `StopForLead` does today; do not change `internal/campaign`.
- `internal/api/leads_test.go` and `internal/api/leads_fixture_test.go` are not in `owns`. New tests go in `leads_stage_test.go`; a new test helper has `stage` in its name, so it cannot clash with another task's in the same package.
- Screens: a screenshot of the Stage panel at 1440 px (light and dark) and 390 px.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestMovingALeadToWonCancelsItsPlannedFollowUps`: email 1 is sent and emails 2 and 3 are scheduled; after the move both are `cancelled`, email 1 is still `sent`, the enrolment is `stopped` with the reason `owner_stage`, and one `enrollment.stopped` is recorded.
- [ ] `TestEachStageFromRepliedOnStopsFollowUps`: a table over `replied`, `positive`, `call_booked`, `won`, `lost`, `disqualified` and `do_not_contact`.
- [ ] `TestMovingALeadToFoundQualifiedOrContactedCancelsNothing`.
- [ ] `TestAStageMoveAddsNothingToTheDoNotContactList`: after a move to Lost the agent's `suppressions` table is unchanged.
- [ ] `TestALeadWithNoEnrolmentStillMoves`, and `TestMovingALeadTwiceStopsOnce`: one `enrollment.stopped`, not two.
- [ ] `TestStageChangeAsToday` and `TestMovingALeadToQualifiedByHandRecordsTheOwnersVerdict` still pass, unedited.
- [ ] `leads.go` and `leads_stage.go` are each under 400 lines.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 1), §4, §11 (R10-1) · architecture §9 (invariant 3)
