---
id: CO-150
title: CI's e2e package fits its time limit (micro-task)
milestone: R7
wave: 47
priority: P0
size: S
area: ci
difficulty: D1
profile: claude-high
reviewers: []
depends_on: [CO-149]
owns: [Makefile]
---

## Context
`make verify` runs `go test -race ./...` with Go's default per-package timeout of 10 minutes. On CI (Linux, `-race`), `internal/e2e` took 449s and 513s on recent `main` runs. Since CO-149 added R7's end-to-end tests, it sometimes runs past 600s and panics with `test timed out after 10m0s`. That has happened on `main` (run 46654320743) and on #425. Every PR's CI is now a coin flip. The fix runs on Claude so that it's fast.

## Target
`Makefile`, the `verify` target.

## Change
1. In `verify`, run the tests with a longer limit: `go test -race -timeout 20m ./...`. Nothing else in the target changes.

## Interfaces
- **Consumes:** nothing.
- **Produces:** nothing.

## Constraints
- Don't change `.github/workflows/ci.yml`, any test, or any other target.
- Don't run the full `make verify` locally (AGENTS.md); CI runs it.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The `verify` target runs `go test -race -timeout 20m ./...`.
- [ ] `make verify` is green on the PR, with the `internal/e2e` line and its duration quoted from the CI log.

## References
CI runs 46654320743 and 46672932651 · AGENTS.md "Commands"
