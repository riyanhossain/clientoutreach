---
id: CO-200
title: Main builds again, one leadsFixture.address in the API tests (micro-task)
milestone: R9
wave: 58
priority: P0
size: S
area: api
difficulty: D1
profile: claude-high
reviewers: []
depends_on: [CO-191, CO-198]
owns: [internal/api/leads_verdict_test.go]
---

## Context
CO-191 (#575) and CO-198 (#577) each passed CI on its own, then merged back to back. Each declares the same test helper in package `api`:

```go
func (f *leadsFixture) address(id string, leadID int64, value string)
```

One is in `internal/api/leads_fixture_test.go:178` and the other in `internal/api/leads_verdict_test.go:153`, with identical bodies. Since #577, `internal/api`'s tests no longer compile, so every open PR's `verify` check fails.

## Change
1. Delete the `address` method from `internal/api/leads_verdict_test.go`. The verdict tests keep calling `f.address`, which now resolves to the identical method in `leads_fixture_test.go`.
2. Drop any import that becomes unused.

Nothing else changes.

## Constraints
- Touch only `internal/api/leads_verdict_test.go`. Don't move or rename the method in `leads_fixture_test.go`.
- Never contact a real person or a live account.

## Acceptance
- [ ] `go vet ./internal/api/...` passes.
- [ ] `go test -race ./internal/api/...` passes, including the verdict and leads tests.
- [ ] `make verify` is green.

## References
CO-191 #575 · CO-198 #577
