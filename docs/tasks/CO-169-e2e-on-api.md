---
id: CO-169
title: The e2e suite drives the JSON API
milestone: R8
wave: 52
priority: P0
size: L
area: e2e
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-156, CO-157, CO-158, CO-159, CO-160, CO-161, CO-162, CO-163, CO-164, CO-165, CO-166, CO-167, CO-168]
owns: [internal/e2e/**]
---

## Context
`internal/e2e` proves each release's exit by posting forms to the old screens' handlers. Those handlers go in CO-170. This task moves every scenario onto the JSON API ([architecture-web.md](../architecture-web.md) §14), so the suite proves the product as the owner now reaches it.

## Target
Every file in `internal/e2e` that posts a form or reads an HTML page (about 15).

## Change
1. A harness that starts the real `api.New` over a real `host.Host` with signed-in requests (a session from `auth`), replacing the form helpers.
2. Each scenario keeps its steps and its assertions; only the way it acts and reads changes (JSON instead of forms and HTML).
3. Keep the suite inside CI's time limit; where it helps, run independent scenarios with `t.Parallel()` (follow-up #431).

## Interfaces
- **Consumes:** every slice's routes (CO-156 to CO-168), `auth`, `host`.
- **Produces:** the API harness CO-171 builds on.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- No scenario loses an assertion. No browser automation.

## Ownership
May edit the paths in `owns`. Ask before touching anything else.

## Acceptance
- [ ] No e2e file imports `internal/web` or parses HTML.
- [ ] Every R1–R7 exit scenario passes on the API, with the same assertions (list them in the PR).
- [ ] The e2e package runs well inside CI's limit (time in the PR).
- [ ] `make verify` is green.

## References
architecture-web.md §14 · follow-up #431
