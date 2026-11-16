---
id: CO-031
title: Run an instance in a container
milestone: R2
wave: 9
priority: P0
size: M
area: fleet
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-026]
owns: [Dockerfile, .dockerignore, Makefile, internal/config/**, internal/web/server.go, internal/web/server_test.go, internal/web/health.go, internal/web/health_test.go, internal/web/origin.go, internal/web/origin_test.go, cmd/outreach/**]
---

## Context
Version 2 runs one copy of the existing service per bot, each in its own container ([PRD-v2 §12](../PRD-v2.md#12-running-it)). Today the program refuses to listen on anything but loopback, reads its secrets from the data directory, and takes "Local" time from the machine, which inside a container is UTC. This task makes the unchanged program safe to run in a container. Read [architecture-fleet §2 and §3](../architecture-fleet.md#2-modes-and-settings).

## Target
`Dockerfile`, `.dockerignore`, `Makefile`, `internal/config/`, `internal/web/server.go`, `internal/web/health.go`.

## Change
1. **`OUTREACH_CONTAINER=1`** allows `OUTREACH_ADDR` to be any address, in `config.Load` and in `web.Server.ListenAndServe`. Without it, both keep refusing non-loopback addresses exactly as now. Add `Config.Container bool`.
2. **`OUTREACH_SECRETS`** overrides the secrets path; the default stays `<data dir>/secrets.env`. The "not readable by group or others" rule stays.
3. **Time zone.** With `OUTREACH_CONTAINER=1`, `config.Load` returns an error naming the fix when `TZ` is empty or not a zone `time.LoadLocation` accepts. Working hours that say "Local" must mean the owner's zone, never UTC.
4. **`OUTREACH_DATA_DIR`** defaults to `/data` when `OUTREACH_CONTAINER=1`.
5. **`GET /healthz`** answers `{"ok":true,"version":"…"}` with status 200, with no token, for any `Host`. It is the only path that skips the loopback-host rule in this task.
6. **`Dockerfile`.** Multi-stage: build a static binary (`CGO_ENABLED=0`) for the build platform's architecture, then copy it onto a minimal base that has CA certificates and time-zone data. Run as a non-root user, `WORKDIR /data`, `ENV OUTREACH_CONTAINER=1 OUTREACH_ADDR=0.0.0.0:7878`, `EXPOSE 7878`, a `HEALTHCHECK` that calls `/healthz` using the binary itself (add `outreach healthcheck`, which exits 0 on a 200), `ENTRYPOINT ["outreach"]`, `CMD ["serve"]`.
7. **`Makefile`.** `make image` builds `outreach:dev`. `make verify` is unchanged and must not need Docker.

## Interfaces
- **Consumes:** version 1's `config` and `web` packages.
- **Produces:** `config.Config.Container`, the `OUTREACH_CONTAINER`, `OUTREACH_SECRETS` and `TZ` behaviour in architecture-fleet §2, `GET /healthz`, `outreach healthcheck`, the image `outreach:dev`.

## Constraints
- Standalone behaviour is unchanged: every existing test passes untouched, and the loopback refusals stay when `OUTREACH_CONTAINER` is unset.
- The image contains no secrets, no database and no source code.
- macOS-only code (the launchd service, desktop notifications) must keep compiling out on Linux.

## Ownership
May edit the paths in `owns` and the shared registry files. In `cmd/outreach/` this task adds the `healthcheck` command only; in `internal/web/origin.go` it lets `/healthz` through and changes nothing else.

## Acceptance
- [ ] `TestLoadAllowsAnyAddrInContainer` and `TestLoadStillRejectsNonLoopbackOutsideContainer`.
- [ ] `TestLoadSecretsPathFromEnv`.
- [ ] `TestLoadRequiresTimeZoneInContainer`: unset and `Mars/Phobos` fail; `America/Chicago` passes.
- [ ] `TestListenAllowsAnyAddrInContainer`.
- [ ] `TestHealthzAnswersForAnyHost`; every other path still refuses a non-loopback `Host`.
- [ ] `make image` succeeds; evidence in the PR: `docker run --rm -e TZ=UTC -p 127.0.0.1:7801:7878 outreach:dev` serves the dashboard at `http://127.0.0.1:7801/`, the container reports healthy, and the process is not root.
- [ ] The image is under 60 MB (state its size in the PR).
- [ ] `make verify` is green without Docker installed.

## References
[PRD-v2 §12](../PRD-v2.md#12-running-it) · [architecture-fleet §2, §3](../architecture-fleet.md#2-modes-and-settings)
