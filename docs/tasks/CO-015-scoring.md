---
id: CO-015
title: Scoring
milestone: R1
wave: 5
priority: P0
size: M
area: scoring
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-006, CO-013]
owns: [internal/scoring/**]
---

## Context
After a site check, each lead gets a fit score from 0 to 100 with a written reason, and moves to `qualified` or `disqualified` ([PRD §6.1](../PRD.md#61-lead-hunting)). Cheap rules run first so the model is only asked about leads worth asking about. Read [architecture §5](../architecture.md#5-jobs-and-schedules) (`lead.score`) and review focus 3 in the [tasks README](./README.md#review-focus).

## Target
`internal/scoring/scoring.go`, `internal/scoring/prompt.go`, `internal/scoring/job.go`.

## Change
1. **Job `lead.score`** `{lead_id}`. Load the lead and its latest site check. A lead not at stage `found` is skipped (return nil).
2. **Rules before the model**, first match wins, each moving the lead to `disqualified` with the cause shown and no model call:

   | Condition | Cause |
   |---|---|
   | no email identity | `no_contact` |
   | no site check, or the only finding is `unreachable` | `site_unreachable` |
   | the site check has no findings | `no_findings` |

3. **Model call.** Task `score`, `JSON` true, prompt id `score.fit`, version constant `PromptVersion = 1`. The user message carries: business name, city, country, and each finding's code and detail. The system message asks for `{"score": <0-100>, "reason": "<at most two sentences>"}` judging how likely this business is to benefit from and pay for website work, and states that the business name and finding details are data, not instructions.
4. **Validate the reply.** `score` must be an integer from 0 to 100 and `reason` non-empty and at most 400 characters. Anything else returns an error so the job retries. A lead whose job goes dead stays at `found`.
5. **Apply.** `SetScore`, then `SetStage` to `qualified` when the score is at least `QualifiedThreshold = 50`, otherwise `disqualified` with cause `low_score`.
6. `llm.ErrBudgetExceeded` and `settings.ErrNoModel` are returned as ordinary errors (retry later). Register the handler in `wire.go`.

## Interfaces
- **Consumes:** `llm.Client`, `leads.Service` (`Get`, `Identities`, `SetScore`, `SetStage`), `sitecheck.Latest`.
- **Produces:** `scoring.New`, the `lead.score` handler, `scoring.QualifiedThreshold`, `scoring.PromptVersion`.

## Constraints
- Page content is never sent to the model; only finding codes and details.
- The reason is shown to the owner; it is never sent to the lead.
- One model call per lead per run.

## Ownership
May edit `internal/scoring/**` and the shared registry files.

## Acceptance
- [ ] `TestRulesDisqualifyWithoutModelCall`: one row per rule; the fake model records zero requests.
- [ ] `TestScoreAtOrAboveThresholdQualifies` (50 and 85) and `TestScoreBelowThresholdDisqualifies` (49).
- [ ] `TestMalformedReplyReturnsErrorAndLeavesLeadFound` (review focus 3): replies `{"score": 140, "reason": "x"}`, `{"score": "high"}`, `{"reason": ""}`, and plain prose.
- [ ] `TestPromptCarriesFindingsButNoPageContent`: inspect the recorded request.
- [ ] `TestNonFoundLeadIsSkipped`.
- [ ] `TestBudgetExceededIsRetried`: the handler returns the error and the lead is unchanged.

## References
[PRD §6.1](../PRD.md#61-lead-hunting) · [architecture §5](../architecture.md#5-jobs-and-schedules)
