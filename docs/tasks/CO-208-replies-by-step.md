---
id: CO-208
title: Replies by step on the campaign screen
milestone: R10
wave: 61
priority: P1
size: M
area: results
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-202]
owns: [internal/results/steps.go, internal/results/steps_test.go, internal/api/campaigns_json.go, internal/api/campaigns_steps.go, internal/api/campaigns_steps_test.go, web/src/routes/campaigns/Campaign.tsx, web/src/routes/campaigns/StepResults.tsx, web/src/routes/campaigns/StepResults.test.tsx]
---

## Context
`internal/results` counts, for a campaign and for each of its angles, how many leads were contacted, replied and were positive (`armSQL` in `arms.go`). It does not say which email earned the reply. An owner deciding whether email 3 is worth sending has nothing to go on.

`results` already defines the terms this task reuses: `replyClasses` (a person answering), `positiveStages` with an `interested` reply (positive), `RangeOf` and `Range.Words()`, which shows counts and "too few to say" below `ShowRateFrom` (20).

## Target
Sends, replies and positive replies for each step of a campaign, in `results`, in the campaign's JSON and as a small table on the campaign screen (architecture-r10 §9.1).

## Change
1. **`results.StepCount{StepNo, Sent, Replied, Positive int}` and `(*results.Service).Steps(ctx, campaignID int64) ([]StepCount, error)`,** in `internal/results/steps.go`. One entry for each step of the campaign, in step order, also a step with nothing sent. Over all time.
   - **Sent:** the campaign's enrolments' outbound messages with that step number and the status `sent`.
   - **Replied:** an enrolment adds at most one reply: its lead's first inbound message with a class in `replyClasses`, received at or after the enrolment's first send. It is counted under the newest step of that enrolment that was sent at or before the reply was received. An inbound row's `sent_at` holds when it was received.
   - **Positive:** of those replies, the ones whose lead `armSQL` counts as positive: an `interested` reply since the first send, or a stage in `positiveStages`.
2. **The JSON.** The campaign's detail (`GET /api/agents/{id}/campaigns/{cid}`) gains `step_results`: for each step its `step_no`, `sent`, and `replies` and `positive` as the rate shape the list already uses (`campaignRate(results.RangeOf(count, sent))`). Build it in a new file, `internal/api/campaigns_steps.go`; `campaigns_json.go` is 379 lines and gains only the field and the call.
3. **The screen.** A new component, `StepResults.tsx`, shown on an existing campaign under its sequence: a small table with the columns Step, Sent, Replies and Positive. Each rate cell shows the server's `words`, so a step with fewer than 20 sends reads "2 of 14: too few to say". A campaign with nothing sent shows one line, "Nothing sent yet.", not a table of zeros. It is not shown for a LinkedIn campaign or a new one.

## Interfaces
- **Produces:** `results.StepCount`, `(*results.Service).Steps`; the campaign field `step_results`.
- **Consumes:** `results.RangeOf`, `replyClasses`, `positiveStages`, `campaignRate`.
- CO-211 reads `step_results` after a reply to email 2.

## Constraints
- `results` only reads. No table, no column, no stored count.
- The thresholds stay constants (R7-4). The "too few to say" rule is `Range.Words()`'s, decided on the server; the screen does not compute a rate.
- A reply is counted once, under one step. An out-of-office, a bounce and a stop that the model never saw are counted as `results` counts them today.
- No chart, no date range, no split by angle.
- Tabular figures on the numbers, tokens for every colour and size, no new dependency (coding-standards §10).
- A new test helper in `internal/api` has `steps` in its name, so it cannot clash with another task's in the same package. `internal/results/fixture_test.go` is not in `owns`.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the table with a step under 20 sends and one at or above, and of "Nothing sent yet."
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `internal/actionlog/types.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use `storetest.New` and `clock.Fake`.
- Names come from [architecture-r10.md](../architecture-r10.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestStepsCountsSendsForEachStep`: a step with nothing sent is listed with zeros.
- [ ] `TestAReplyIsCountedUnderTheNewestStepSentBeforeIt`: a reply after email 2 and before email 3 counts under step 2; one after email 1 only counts under step 1.
- [ ] `TestAnEnrolmentAddsOneReplyHoweverManyMessagesArrive`.
- [ ] `TestAPositiveReplyIsCountedUnderItsStep`: by an `interested` class, and by a stage the owner set.
- [ ] `TestOutOfOfficeAndBouncesAreNotReplies`.
- [ ] `TestStepsStaysInItsCampaign`: another campaign's sends and replies are not counted.
- [ ] `TestCampaignJSONCarriesStepResults`: the counts, and `words` reading "too few to say" under 20 sends and a rate at 20.
- [ ] Vitest: the table shows the server's words, and "Nothing sent yet." when no step has a send.
- [ ] `campaigns_json.go` is under 400 lines.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r10 §2 (decision 6), §9.1 · architecture-fleet §17.2 (counts, rates and R7-4) · CO-132
