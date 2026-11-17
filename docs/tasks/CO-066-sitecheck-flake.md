---
id: CO-066
title: The two-megabyte cut-off test doesn't depend on machine load
milestone: R3
wave: 20
priority: P2
size: S
area: sitecheck
difficulty: D1
profile: claude-sonnet
reviewers: []
depends_on: [CO-048]
owns: [internal/sitecheck/safeclient_test.go]
---

## Context
Follow-up #200. `TestBodyLargerThanTwoMegabytesIsCutOff` has timed out four times under machine load (load average 20 to 55) during R3 workers' `make verify`, and passes alone and on `main`. Its fake server streams an endless body, and the check runs under a 10-second watchdog (`checkWithin`). Under load, reading 2 MB through the fake network takes longer than that. Tests must be deterministic and must not depend on real time (coding-standards §6).

## Target
`internal/sitecheck/safeclient_test.go`, the one test.

## Change
1. The fake server writes a **finite** body larger than the cap (for example 4 MB), not an endless one. The test still proves that the client reads exactly `2<<20` bytes and that the check reports the page as reachable and mobile-ready.
2. Keep a watchdog only as a hang guard, with a limit generous enough that load can't trip it (for example 2 minutes). Don't assert on elapsed time.
3. The assertion that the server stopped writing near 2 MB becomes: the server wrote no more than the finite body.

## Interfaces
None.

## Constraints
- Test-only. `safeclient.go` and every other test stay unchanged.

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] The test passes with `go test -race -count=20 ./internal/sitecheck/ -run TestBodyLargerThanTwoMegabytesIsCutOff` (paste the result).
- [ ] It still fails if the 2 MB cap in `safeclient.go` is removed (paste that run; restore the code after).
- [ ] `make verify` is green.

## References
Follow-up #200 · CO-013
