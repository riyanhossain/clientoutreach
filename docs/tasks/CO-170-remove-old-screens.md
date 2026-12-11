---
id: CO-170
title: Remove the old screens
milestone: R8
wave: 53
priority: P0
size: M
area: web
difficulty: D2
profile: copilot-auto
reviewers: []
depends_on: [CO-169, CO-177]
owns: [internal/web/**, internal/app/wire.go, internal/app/build.go, design/out/**, design/build.mjs, design/styles.css, design/README.md, internal/app/services_test.go, internal/app/services.go]
---

## Context
Every screen now runs on the JSON API and the e2e suite no longer touches `internal/web` (CO-169). The old `html/template` screens can go ([architecture-web.md](../architecture-web.md) §12).

## Target
`internal/web` and the old design files.

## Change
1. Delete `internal/web` (templates, `static/` including `htmx.min.js`, render helpers, handlers, their tests), and the lines in `internal/app` that build it.
2. Move anything still used elsewhere out first (there should be nothing: `ask` if there is).
3. The old design: delete `design/out/`, `design/build.mjs` and `design/styles.css`; `design/README.md` points to `design/web/` as the approved design.

## Interfaces
- **Consumes:** nothing new.
- **Produces:** nothing new.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- Delete only; change no behaviour.

## Ownership
May edit the paths in `owns`. Ask before touching anything else.

## Acceptance
- [ ] `grep -rn 'internal/web"' --include=*.go .` finds nothing; `htmx` appears nowhere.
- [ ] `go build ./...` and every test pass.
- [ ] `make verify` is green.

## References
architecture-web.md §12
