---
id: CO-185
title: Jobs survive a restart, wait out the budget and say when they die
milestone: R9
wave: 55
priority: P0
size: L
area: jobs
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-181]
owns: [internal/jobs/**, internal/llm/**, internal/api/costs*.go, web/src/routes/costs/**]
---

## Context
Four faults in the queue, all found by reading the code:
- At start, only `running` jobs older than 15 minutes are requeued (`jobs/queue.go`, `staleLock`). A job orphaned by a kill keeps its dedupe key, so its schedule cannot enqueue again until then. Docker kills after 10 seconds while handlers are given 30.
- A job that meets `llm.ErrBudgetExceeded` uses its five attempts in about 2.6 hours and dies, though the budget only resets the next day.
- A dead job raises no alert.
- A model reply without a cost is stored as zero (`llm/openrouter.go`), so the budget cannot see it and the Costs screen shows nothing wrong.

## Target
A queue that loses nothing on a restart, waits for the budget, and reports a dead job (architecture-r9 §9.1, §9.2).

## Change
1. **Requeue everything at start.** `Queue.start` returns every `running` job to `queued`, without counting an attempt, whatever its `locked_at`. Remove `staleLock`. This is safe because one process holds a data directory (`cmd/outreach/lock.go`), handlers are already written to run more than once, and a re-run `message.send` finds its open ledger row and is shown to the owner, never sent again (invariant 2). `TestStaleRunningJobIsRequeuedOnStart` asserts the old rule: rewrite it.
2. **The budget waits.** The error `llm` returns when the budget is spent still satisfies `errors.Is(err, llm.ErrBudgetExceeded)` and gains a method `RetryAt() time.Time`: the start of the next budget day, counted as `llm/spend.go` counts days. When a handler's error carries `RetryAt`, the queue requeues the job for that time without counting an attempt. `jobs` learns this from the method alone and imports nothing below it.
3. **`(*jobs.Queue).OnDead(fn func(ctx context.Context, kind string, jobID int64))`.** It is called once, after the transaction that marks a job dead commits. This task adds the hook and its test. Append to `wire.go` a call that raises a `needs_review` alert naming the job kind.
4. **`jobs.prune`,** a daily job: it deletes `done` and `dead` jobs older than 30 days. The action log keeps the history.
5. **Cost unknown.** The Costs API marks the calls whose provider reply carried no cost, and the Costs screen shows "cost unknown" for them and one sentence saying the budget cannot count them. The stored cost stays zero.

## Interfaces
- **Produces:** `(*jobs.Queue).OnDead`; the `RetryAt` method on the budget error; the job kind `jobs.prune`.
- **Consumes:** `clock.Clock`, `actionlog`.
- `stop_grace_period` in Compose belongs to CO-193, not to this task.

## Constraints
- `jobs` may import only the packages above it in architecture §3. It must not import `llm` or `notify`.
- A requeued job never counts an attempt, and a budget wait never kills a job.
- Screens: screenshots at 1440 px (light and dark) and 390 px of Costs with a call of unknown cost.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestEveryRunningJobIsRequeuedOnStart`: a job locked one second ago runs again, with no attempt counted.
- [ ] `TestScheduleEnqueuesAgainAfterItsJobWasOrphaned`.
- [ ] `TestRerunSendJobSendsNothingTwice`, in `internal/jobs` or through a handler fake: the second run changes nothing.
- [ ] `TestBudgetErrorRequeuesForTheNextBudgetDay`: no attempt counted, and the job is never dead.
- [ ] `TestBudgetErrorStillIsErrBudgetExceeded`.
- [ ] `TestOnDeadIsCalledOnceWhenAJobDies`, and not for a job that will retry.
- [ ] `TestPruneKeepsJobsYoungerThanThirtyDays`, and never deletes a `queued` or `running` job.
- [ ] `TestCostsMarksCallsWithNoCost`, and a Vitest test for the "cost unknown" label.
- [ ] `make verify` is green.

## References
architecture-r9 §9.1, §9.2 · audit P0-4, P1-11, P1-13 · architecture §9 (invariant 2)
