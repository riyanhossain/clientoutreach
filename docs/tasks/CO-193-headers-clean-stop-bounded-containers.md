---
id: CO-193
title: Safe headers, a clean stop and bounded containers
milestone: R9
wave: 56
priority: P0
size: S
area: deploy
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-185, CO-188]
owns: [docker-compose.yml, deploy/compose_test.go, deploy/dokploy_test.go, internal/api/server*.go, cmd/outreach/serve.go, deploy/compose_limits_test.go]
---

## Context
Small hardening of the service as it runs on a server:
- Docker kills a container 10 seconds after asking it to stop, while the job queue gives its handlers 30 (`internal/jobs/run.go`). CO-185 makes a kill harmless; this task makes it rare.
- `OUTREACH_COMPANY_DOMAIN` (CO-188) reaches the service only if Compose passes it.
- The API sends no `Strict-Transport-Security` and no `X-Content-Type-Options`.
- The browser and Postiz containers have memory limits and no CPU limits, so one of them can starve the service on a 2-vCPU server.

## Target
The Compose file and the API's headers (architecture-r9 §9.5).

## Change
1. **`stop_grace_period: 45s`** on the `outreach` service.
2. **`OUTREACH_COMPANY_DOMAIN`** is passed to `outreach` from `.env`, empty when unset.
3. **`cpus` limits** on each `browser-N` container and on the Postiz services. Choose values that leave `outreach` one full CPU on a 2-vCPU machine, and say in the PR why.
4. **Headers on every answer** from the API and the app's files: `X-Content-Type-Options: nosniff`, and `Strict-Transport-Security: max-age=31536000` when the public address is HTTPS. On a computer (plain HTTP on `127.0.0.1`) the second is not sent.

## Interfaces
- **Consumes:** the variable name from CO-188.
- CO-199 adds the `searxng` service to this file after this task merges.

## Constraints
- Nothing in the stack may depend on one Docker runtime or on macOS. First check the current Compose documentation for `cpus` and `stop_grace_period`, and that the Dokploy deploy honours them.
- No new published port.
- A write timeout on the server is deferred (architecture-r9 §17). Don't add one.
- No migration.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `internal/app/wire.go`, `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, `cmd/outreach/main.go`, `internal/settings/defaults.go`, `go.mod`, `go.sum`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. Tests use the in-process fakes; no test reads real DNS, a real site or a real mailbox.
- Names come from [architecture-r9.md](../architecture-r9.md) §10. If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestOutreachHasAStopGracePeriodOf45s` in `deploy/compose_test.go`.
- [ ] `TestComposePassesTheCompanyDomain`: set and unset.
- [ ] `TestBrowserAndPublishingContainersHaveCPULimits`.
- [ ] `TestEveryAnswerSaysNoSniff`, for an API route and for a file of the app.
- [ ] `TestHSTSOnlyWhenThePublicAddressIsHTTPS`.
- [ ] `TestRemoteViewStillConnects` still passes.
- [ ] `make verify` is green.

## References
architecture-r9 §9.1, §9.5 · audit P0-4 and the P2 items on headers and CPU limits · architecture-web §8
