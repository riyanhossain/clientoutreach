---
id: CO-145
title: Main builds again, one resultsService in web (micro-task)
milestone: R7
wave: 44
priority: P0
size: S
area: web
difficulty: D1
profile: claude-high
reviewers: []
depends_on: [CO-135, CO-136]
owns: [internal/web/quality.go]
---

## Context
CO-135 (#412) and CO-136 (#413) each passed CI on their own, then merged back to back. Each declares the same method in `internal/web`:

```go
func (s *Server) resultsService() *results.Service
```

It is in `campaigns_compare.go` and `quality.go`, with identical bodies. Since #413, `main` no longer builds (`method Server.resultsService already declared`), so every open R7 PR fails CI. The fix runs on Claude so that it's fast and doesn't use the last Antigravity account's quota.

## Target
`internal/web/quality.go`.

## Change
1. Delete the `resultsService` method from `internal/web/quality.go`. The Quality handler keeps calling `s.resultsService()`, which now resolves to the identical method in `campaigns_compare.go`.
2. Drop any import in `quality.go` that becomes unused.

Nothing else changes.

## Interfaces
- **Consumes:** `(*Server).resultsService` in `internal/web/campaigns_compare.go` (CO-135).
- **Produces:** nothing new.

## Constraints
- Touch only `internal/web/quality.go`. Don't move or rename the method in `campaigns_compare.go`.
- Never contact a real person or a live account.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `go build ./...` and `go vet ./...` pass on the branch.
- [ ] `go test -race ./internal/web/...` passes, including the Quality and Campaigns tests.
- [ ] `make verify` is green.

## References
CO-135 #412 · CO-136 #413
