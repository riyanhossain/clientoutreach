---
id: CO-181
title: The Needs list answers an empty list, never null (micro-task)
milestone: R8
wave: 54
priority: P0
size: S
area: api
difficulty: D1
profile: claude-high
reviewers: []
depends_on: [CO-156]
owns: [internal/api/needs*.go, internal/api/overview*.go, web/src/routes/needs/**, web/src/routes/overview/**]
---

## Context
On the owner's live install, `/needs` fails with an error. `GET /api/needs` answers `{"needs": null}`, and `GET /api/overview` answers `"needs": null` too, whenever nothing needs the owner, which includes a fresh install. `internal/api/needs.go` builds the list with `var items []needJSON`, and a nil slice encodes as `null`. The Needs screen then reads `data.needs` as an array and fails. It happens with agents as well as without, whenever the list is empty.

## Change
1. In `internal/api/needs.go`, both places that build `items` start from an empty slice, so the answer is always `"needs": []`. That covers both `/api/needs` and the overview's `needs`.
2. The Needs screen and the Overview treat a missing or empty `needs` as an empty list, and show the empty state ("Nothing needs you right now"), never an error.

Nothing else changes.

## Acceptance
- [ ] `TestNeedsIsAnEmptyListWhenNothingNeedsYou`: with no agents, and with agents but no needs, the body is `{"needs":[]}`. The overview's `needs` is `[]` too.
- [ ] Vitest: the Needs screen renders its empty state for `[]`.
- [ ] `make verify` is green.

## References
CO-156 #482
