---
id: CO-147
title: The pool e2e no longer flakes (follow-up #351)
milestone: R7
wave: 47
priority: P1
size: S
area: e2e
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-064]
owns: [internal/e2e/pool_test.go, internal/e2e/pool_harness_test.go]
---

## Context
Follow-up #351. CI once failed `TestBouncesPauseOnlyThatMailbox` in `internal/e2e/pool_test.go`, counting 17 of 18 first contacts (run before 46532289280, on PR #348). It passed on a re-run and locally. The test advances a day, then expects all 18 sends, so one send is probably still queued or depends on wall-clock time when the count is read.

## Target
The R3 pool e2e and its harness.

## Change
1. **Find the timing dependence.**
   - Run the test many times under `-race`: `go test -race -count=50 -run TestBouncesPauseOnlyThatMailbox ./internal/e2e/`.
   - Read the harness's `advance`, `advanceDays` and `runUntilSent`.
   - Look for anything that reads the wall clock, a `time.Sleep`, a goroutine the test doesn't wait for, or a job left due but not run.
2. **Make the test deterministic.**
   - Fix it in the harness, so every pool test gains: after advancing the fake clock, drain the queue until no job is due, or wait for the exact count with the harness's bounded wait.
   - Change the test's own assertions only if one is wrong.
3. **Apply the fix to the other pool tests in the file.** Say in the PR what the cause was.

## Interfaces
- **Consumes:** the R3 pool harness (CO-064); `clock.Fake`; the job queue's `RunOnce`.
- **Produces:** nothing new.

## Constraints
- No sleeps and no wall-clock time (coding-standards §6).
- Don't weaken an assertion to make the test pass.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else, including another package's code if the cause is there.

## Acceptance
- [ ] `go test -race -count=50 -run 'TestBouncesPauseOnlyThatMailbox|TestThreeMailboxesShareTheWork' ./internal/e2e/` passes 50 of 50, with the output in the PR.
- [ ] The PR names the cause.
- [ ] `make verify` is green.

## References
#351 · CO-064 · coding-standards §6
