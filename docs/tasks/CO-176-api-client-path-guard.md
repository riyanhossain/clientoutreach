---
id: CO-176
title: The API client refuses a path that normalises to another (micro-task)
milestone: R8
wave: 50
priority: P2
size: S
area: web
difficulty: D1
profile: copilot-auto
reviewers: []
depends_on: [CO-152]
owns: [web/src/api/client.ts, web/src/api/client.test.ts]
---

## Context
Some screens read the agent ID with React Router's `useParams`, which decodes `%2F`. A crafted link such as `/agents/ag_aaaaaaaaaaaa%2F..%2Fag_bbbbbbbbbbbb/approvals` makes the screen call another agent's API path. The owner can see every agent anyway, so it is not a leak. But an action could land on a different agent from the one on screen. CO-158 raised this.

## Target
`web/src/api/client.ts`.

## Change
1. `api()` refuses, before any request, a path whose normalised form differs from the path as given: `new URL(path, location.origin).pathname` plus its search must equal `path`. It throws an `ApiError` with status 0 and code `bad_path`.
2. One Vitest test proves a path with `..` or a decoded `/` in a segment is refused and sends no request, while an ordinary path still works.

Nothing else changes.

## Constraints
- Touch only the paths in `owns`.

## Acceptance
- [ ] The Vitest test above passes.
- [ ] `make verify` is green.

## References
CO-152 #469 · CO-158 #479
