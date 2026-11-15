---
id: CO-010
title: Serve command, uptime and launchd service
milestone: R0
wave: 5
priority: P0
size: L
area: app
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-007, CO-008]
owns: [internal/service/**, internal/app/**, cmd/**, docs/runbooks/install.md]
---

## Context
This task turns the parts into a running program: `outreach serve` builds every package, starts the job runner and the dashboard, records when it was and was not running, and can install itself to start at login. It is the **R0 exit**: the bot runs at login and visibly logs a scheduled job ([PRD §9](../PRD.md#9-releases)). Read [architecture §1](../architecture.md#1-shape), [§2](../architecture.md#2-runtime) and [§5](../architecture.md#5-jobs-and-schedules).

## Target
`internal/app/app.go`, `internal/app/wire.go`, `internal/app/uptime.go`, `internal/app/lock.go`, `internal/service/`, `cmd/outreach/main.go`, `docs/runbooks/install.md`.

## Change
1. **Wiring.** `build` opens the database, calls `settings.SeedCountries`, and constructs `actionlog`, `settings`, `jobs`, `llm` (with the key from `secrets.env`; an empty key is allowed and only fails when a call is made), `notify` and `web`. `Run` starts the queue and the web server, records `system.started`, and on shutdown records `system.stopped`.
2. **Single instance.** Take an exclusive advisory lock on `<data dir>/outreach.lock`. A second `serve` on the same data directory exits with a clear message and a non-zero code.
3. **Uptime.** On start, insert an `uptime_spans` row. The `system.heartbeat` job, scheduled every minute, sets the current span's `last_seen_at`. On start, if the previous span's `last_seen_at` is more than 6 hours before now, raise a `not_running` alert stating the gap.
4. **Budget alert.** The heartbeat also checks spend: when today's spend is at or above the daily budget, raise one `budget_reached` alert (the notifier's duplicate rule keeps it to one while unread).
5. **`outreach service install | uninstall | status`** (macOS only; other systems print "not supported" and exit 1). Read Apple's current `launchd.plist` and `launchctl` documentation first.
   - `install` writes `~/Library/LaunchAgents/com.clientoutreach.outreach.plist` with: the absolute path of the running binary and `serve` as arguments, `RunAtLoad` and `KeepAlive` true, `OUTREACH_DATA_DIR` in the environment, and stderr and stdout going to `<data dir>/logs/outreach.log`. It then loads the agent for the current user.
   - `uninstall` unloads it and removes the file. `status` reports whether it is loaded and running.
   - The plist is rendered from a template with XML escaping. The `launchctl` runner is injectable for tests.
6. **`docs/runbooks/install.md`.** For the owner: build, put the binary somewhere stable, create `secrets.env` with mode `600` (key names only, no values), run `outreach service install`, open the dashboard address, and how to uninstall and where logs are.

## Interfaces
- **Consumes:** every R0 package.
- **Produces:** a working `outreach serve`, the `system.heartbeat` job, `outreach service` commands, and `internal/app/wire.go` populated with the R0 packages for later tasks to append to.

## Constraints
- Tests never load a real launchd agent or write outside `t.TempDir()`.
- The plist must not contain secrets; they stay in `secrets.env`.
- `wire.go` stays a flat, readable list: construct, register handlers, register schedules.

## Ownership
May edit the paths in `owns`. `internal/app/wire.go` remains a shared registry file.

## Acceptance
- [ ] `TestServeRunsHeartbeatAndShowsItOnSystemPage`: start the app on a temp data dir and a free loopback port, drive the queue once, and `GET /system` lists `system.heartbeat` as done.
- [ ] `TestStartAndStopAreRecorded`: `system.started` and `system.stopped` actions exist after a clean shutdown.
- [ ] `TestSecondInstanceIsRefused`.
- [ ] `TestHeartbeatExtendsUptimeSpan`.
- [ ] `TestLongGapRaisesNotRunningAlert`: previous span ended 8 hours ago → one alert; 10 minutes ago → none.
- [ ] `TestBudgetReachedRaisesOneAlert`.
- [ ] `TestPlistMatchesGolden`, including a data directory path containing `&` and a space.
- [ ] `TestInstallCallsLaunchctlWithExpectedArguments` using the injected runner.
- [ ] `TestServeStartsWithoutSecretsFile`.
- [ ] Evidence in the PR: `make build`, run `bin/outreach serve` with a temporary data directory, and a screenshot of the System screen showing the heartbeat.

## References
[PRD §9](../PRD.md#9-releases) · [architecture §2, §5](../architecture.md#2-runtime) · Apple `launchd.plist` and `launchctl` manual pages
