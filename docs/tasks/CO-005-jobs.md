---
id: CO-005
title: Job queue and schedules
milestone: R0
wave: 3
priority: P0
size: L
area: jobs
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-003]
owns: [internal/jobs/**]
---

## Context
All background work (hunting, checking, scoring, drafting, sending, polling) runs as jobs stored in SQLite, so nothing is lost when the computer sleeps or the program restarts. Recurring work is driven by schedules. Read [architecture §5](../architecture.md#5-jobs-and-schedules), [§3.1 `jobs`](../architecture.md#31-exported-interfaces) and review focus 1 in the [tasks README](./README.md#review-focus).

## Target
`internal/jobs/queue.go`, `internal/jobs/schedule.go`, `internal/jobs/options.go`.

## Change
1. **Enqueue.** `Enqueue` / `EnqueueTx` insert a `queued` row with JSON payload. Options: `RunAt(t)` (default now), `DedupeKey(k)`, `MaxAttempts(n)` (default 5). When a job with the same dedupe key is `queued` or `running`, return that job's id and insert nothing. When a job finishes (`done` or `dead`), clear its `dedupe_key` so the key can be used again.
2. **`RunOnce`.** In order: enqueue every due schedule, then claim and run every job with `status = 'queued'` and `run_at <= now`, oldest `run_at` first, one at a time. Returns the number of jobs run. This is what tests drive with a fake clock.
3. **`Run`.** Calls the same logic on a one-second ticker with up to 4 jobs running at once, until the context ends; then waits up to 30 seconds for running handlers.
4. **Outcome of a handler.**
   - `nil` → `done`, `finished_at` set.
   - an error → `attempts+1`; if attempts reached `max_attempts`, `dead`; otherwise back to `queued` with `run_at` = now + backoff of 1 min, 5 min, 30 min, 2 h (the last value repeats). Record `job.failed` with the kind and error text.
   - `Permanent(err)` → `dead` immediately.
   - a panic → recovered and treated as an error.
   - reaching `dead` records `job.dead`.
   - a kind with no registered handler → `dead` with `last_error` "no handler".
5. **Stale locks.** On start, a `running` job whose `locked_at` is older than 15 minutes is returned to `queued` without counting an attempt.
6. **Schedules.** `Schedule(name, kind, every)` upserts the row, keeping an existing `next_run_at`. When `now >= next_run_at`, enqueue one job of that kind with dedupe key `schedule:<name>`, then set `next_run_at = now + every` and `last_run_at = now`. Because the next run is measured from **now**, a schedule missed for three days runs once, not hundreds of times.
7. **`Stats`.** Counts per status, the age of the oldest queued job, the last 20 failed or dead jobs (id, kind, error, time), and every schedule with its last and next run.

## Interfaces
- **Consumes:** `actionlog.Log` (`job.failed`, `job.dead`), `clock.Clock`, the `jobs` and `schedules` tables.
- **Produces:** everything under `// jobs` in architecture §3.1, plus `jobs.Stats{ByStatus map[string]int; OldestQueued time.Duration; RecentFailures []Failure; Schedules []ScheduleInfo}`.

## Constraints
- Handlers must be safe to run more than once; the queue guarantees at-least-once, not exactly-once. Say so in the `Handler` doc comment.
- No sleeping in tests: every test drives `RunOnce` with `clock.Fake`.
- Payloads are JSON; the queue never interprets them.

## Ownership
May edit `internal/jobs/**`.

## Acceptance
- [ ] `TestJobRunsOnceAndIsDone`.
- [ ] `TestRunAtDelaysJob`: not run before its time, run after `Advance`.
- [ ] `TestFailedJobBacksOffThenDies`: attempts at +1 min, +5 min, +30 min, +2 h, then `dead`; five `job.failed` rows and one `job.dead` row.
- [ ] `TestPermanentErrorIsDeadImmediately`.
- [ ] `TestPanicIsRecoveredAsFailure`.
- [ ] `TestDedupeKeyReturnsExistingJob`, and `TestDedupeKeyReusableAfterFinish`.
- [ ] `TestUnknownKindIsDead`.
- [ ] `TestStaleRunningJobIsRequeuedOnStart`.
- [ ] `TestScheduleRunsEveryInterval`.
- [ ] `TestMissedScheduleRunsOnceAfterLongSleep` (review focus 1): a 5-minute schedule, clock advanced 3 days, one `RunOnce` → exactly one job of that kind.
- [ ] `TestRunStopsOnContextCancel`: returns within the grace period and leaves no job `running`.
- [ ] `go test -race ./internal/jobs/...` passes.

## References
[architecture §5](../architecture.md#5-jobs-and-schedules) · [PRD §10](../PRD.md#10-risks) (computer asleep)
