---
id: CO-016
title: Campaigns, variants and enrolment
milestone: R1
wave: 5
priority: P0
size: L
area: campaign
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-005, CO-012]
owns: [internal/campaign/**, internal/app/app_test.go]
---

## Context
A campaign is a named combination of segment, lead source, channel, message sequence and daily cap; it is the unit the dashboard compares ([PRD §5.1](../PRD.md#51-who-to-target)). This package stores campaigns with their steps and variants, feeds the lead source, and enrols qualified leads. Read [architecture §3.1 `campaign`](../architecture.md#31-exported-interfaces), [§4](../architecture.md#4-database) and [§5](../architecture.md#5-jobs-and-schedules).

## Target
`internal/campaign/campaign.go`, `internal/campaign/enroll.go`, `internal/campaign/jobs.go`.

## Change
1. **`Save`** creates or updates a campaign with its steps and variants in one transaction. Validation:
   - name non-empty and unique; segment `A`, `B` or `C`; channel `email` (the only channel in R1); source `osm` or `manual`;
   - every country code exists in `countries`;
   - `DailyCap` from 1 to 50; `MinScore` from 0 to 100;
   - one to three steps, numbered from 1 without gaps, `OffsetDays` 0 for step 1 and strictly increasing, each brief non-empty;
   - at least one active variant; variant names unique.

   When no steps are given, use the PRD's three: offsets 0, 4 and 10 with the briefs in [PRD §5.3](../PRD.md#53-motion-2-cold-email-built-on-a-real-observation). When no variants are given, create one named `default` with an empty brief.
2. **Job `campaign.source`** (every 24 hours): for each `active` campaign with source `osm`, enqueue one `source.osm.fetch` per area in `source_config_json`, with dedupe key `osm:<campaign_id>:<area id>`.
3. **Job `campaign.enroll`** (every hour): for each `active` campaign, pick leads that meet all of:
   - stage `qualified`, the campaign's segment, a country in the campaign's list, score at least `MinScore`;
   - no existing enrolment in any campaign;
   - at least one email identity;
   - `guard.Suppressed` is `none`;
   - the country's email mode is not `off`.

   Enrol highest score first, up to `DailyCap` new enrolments per local day, and stop while the campaign has `2 × DailyCap` or more enrolments in `drafting` or `pending_approval` (so the approval queue does not flood while the owner is away).
4. **`Enroll`.** Picks one active variant at random (source injectable with `WithRand`), inserts the enrolment with status `drafting`, records `enrollment.created`, and enqueues `draft.sequence` with dedupe key `draft:<enrollment_id>`, all in one transaction.
5. **Stuck drafts.** `campaign.enroll` also re-enqueues `draft.sequence` for enrolments that have been `drafting` for more than an hour.
6. **`Stop` / `StopForLead`.** Set status `stopped` with the reason; set every message of the enrolment in `draft`, `approved` or `scheduled` to `cancelled`; record `enrollment.stopped`. Already `stopped` or `completed` is a no-op. Reasons used across the system: `replied`, `owner_handled`, `bounced`, `rejected`, `suppressed`, `country_mode`, `draft_invalid`, `send_failed`, `manual`.
7. Register both handlers and schedules in `wire.go`.

## Interfaces
- **Consumes:** `settings.Store` (`Country`, `WorkingHours`), `leads.Service` (`List`, `Identities`), `safety.Guard.Suppressed`, `jobs.Queue`, `actionlog.Log`; the `campaigns`, `campaign_steps`, `variants`, `enrollments` and `messages` tables.
- **Produces:** everything under `// campaign` in architecture §3.1, plus `campaign.WithRand`, `func (s *Service) Enrollment(ctx, id int64) (Enrollment, error)`, `func (s *Service) Counts(ctx, campaignID int64) (map[string]int, error)` (enrolments by status), and the two job handlers.

## Constraints
- This package never sends and never drafts.
- A lead is enrolled in at most one campaign, ever, in R1.
- Random variant choice must be reproducible in tests through the injected source.

## Ownership
May edit `internal/campaign/**` and the shared registry files.

## Acceptance
- [ ] `TestSaveValidation`: one table test, one row per rule above.
- [ ] `TestSaveAppliesDefaultStepsAndVariant`: offsets 0, 4, 10 and a `default` variant.
- [ ] `TestSourceJobEnqueuesOneFetchPerArea`, once per run even when run twice.
- [ ] `TestEnrollSelectsOnlyEligibleLeads`: one lead failing each condition in rule 3, and one passing.
- [ ] `TestEnrollRespectsDailyCapAndBacklogLimit`.
- [ ] `TestEnrollHighestScoreFirst`.
- [ ] `TestEnrollAssignsVariantsAcrossActiveOnes` with a seeded source; an inactive variant is never chosen.
- [ ] `TestEnrollCreatesEnrollmentActionAndDraftJobAtomically`.
- [ ] `TestStuckDraftIsReEnqueued`.
- [ ] `TestStopCancelsUnsentMessagesAndIsIdempotent`.

## References
[PRD §5.1, §5.3](../PRD.md#51-who-to-target) · [architecture §3.1, §5](../architecture.md#31-exported-interfaces)
