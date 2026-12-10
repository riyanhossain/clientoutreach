---
id: CO-172
title: Faster CI, parallel jobs and docs-only PRs skip the Go suite (micro-task)
milestone: R8
wave: 47
priority: P0
size: S
area: ci
difficulty: D2
profile: copilot-auto
reviewers: []
depends_on: [CO-149]
owns: [.github/workflows/**, Makefile]
---

## Context
CI's one `verify` job runs `make verify` end to end. It took about 16 minutes on 2026-12-10 (plan PR #432). On the last green `main` run, `go test -race ./...` spent 508 s in `internal/e2e`, 286 s in `internal/improve`, 168 s in `internal/web` and 127 s in `internal/safety`, out of 1,724 s across 59 packages. A docs-only plan PR waits the same 16 minutes. R8 has 22 PRs ahead, so the owner asked for faster CI.

The merge gate (`scripts/orca/dispatch.mjs`, `ciProblems` and `checkProblems`) needs a check named exactly `verify`. It blocks on any pending or failing check, and counts `SKIPPED` as passing.

## Target
`.github/workflows/ci.yml` and the Makefile.

## Change
1. **Split into parallel jobs** in `ci.yml`, each with `actions/setup-go` and its module and build cache:
   - `changes`: decides whether the PR touches anything but docs. "Docs only" means every changed path matches `docs/**`, `**/*.md` or `design/**`. On a push to `main`, code always counts as changed.
   - `lint`, if code changed: the gofmt check, `go vet ./...`, `go build ./...` and `GOOS=darwin GOARCH=arm64 go build ./...`.
   - `test`, if code changed: `go test -race -timeout 20m` on every package except `internal/e2e`.
   - `e2e`, if code changed: `go test -race -timeout 20m ./internal/e2e/...`, sharded across 2 to 3 jobs (a matrix of `-run` patterns over the top-level test names) if that clearly shortens the slowest job. Every top-level test must land in exactly one shard. Add a check that fails when a new test matches no shard.
   - `verify`: `needs` all the above, runs `if: always()`, and fails unless each needed job succeeded or was skipped. It is the one check the gate requires, so keep that name.
2. **The Makefile** keeps `make verify` as the whole run for local use. Add targets the jobs call, such as `lint`, `test-unit` and `test-e2e`, so CI and local runs stay the same commands.
3. **Report the slowest tests.** In the PR, list the 5 slowest tests in `internal/improve` and `internal/web` from `go test -json` timings, and say why each is slow if it's obvious. Change no test in this task; the PM files follow-ups.

## Interfaces
- **Consumes:** the gate's rules above.
- **Produces:** the jobs `changes`, `lint`, `test`, `e2e` and `verify`, and the Makefile targets. CO-152 then adds a `web` job.

## Constraints
- No paid runners. Use `ubuntu-latest`, as today.
- Every test that runs today still runs on every code PR and on every push to `main`, with `-race` and the 20-minute timeout.
- Never contact a real person or a live account.

## Ownership
May edit the paths in `owns`. Ask before touching anything else.

## Acceptance
- [ ] On this PR, every job runs and `verify` passes. Paste the time of each job and the PR's total wall time; the target is under 10 minutes.
- [ ] A docs-only test commit pushed to a scratch branch, with a PR opened and then closed, shows `verify` passing in under 2 minutes with the Go jobs skipped. Link it.
- [ ] A deliberately failing unit test on a scratch PR makes `verify` fail. Link it, then close it.
- [ ] The slowest-tests list is in the PR.

## References
PR #432 (16-minute CI) · `scripts/orca/dispatch.mjs` `ciProblems`
