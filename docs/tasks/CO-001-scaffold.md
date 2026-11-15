---
id: CO-001
title: Scaffold, config, clock and CI
milestone: R0
wave: 0
priority: P0
size: M
area: foundation
difficulty: D2
profile: claude-high
reviewers: []
depends_on: []
owns: [go.mod, go.sum, Makefile, README.md, .gitignore, cmd/**, internal/config/**, internal/clock/**, internal/app/**, .github/workflows/ci.yml]
---

## Context
The repository holds only documents and PM tooling. This task creates the Go module, the `outreach` binary with its command skeleton, configuration loading, the clock every other package uses, and the CI check the merge gate depends on. Read [architecture §2](../architecture.md#2-runtime) and [§3.1](../architecture.md#31-exported-interfaces) (`config`, `clock`).

## Target
`go.mod`, `Makefile`, `cmd/outreach/main.go`, `internal/config/`, `internal/clock/`, `internal/app/app.go`, `internal/app/wire.go`, `.github/workflows/ci.yml`, `README.md`.

## Change
1. **Module.** `go mod init github.com/riyanhossain/clientoutreach` with the current stable Go release. Keep the `go` and `toolchain` lines `go mod` writes.
2. **`Makefile`.**
   - `verify`: fails if `gofmt -l .` prints anything; then `go vet ./...`, `go test -race ./...`, `go build ./...`.
   - `build`: writes `bin/outreach`, setting `main.version` from `git describe --always --dirty` through `-ldflags`.
   - `run`: `OUTREACH_DATA_DIR=./.data go run ./cmd/outreach serve`. Add `.data/` to `.gitignore`.
3. **`cmd/outreach/main.go`.** Subcommands with the standard `flag` package: `serve` and `version`. No arguments or an unknown command prints usage to stderr and exits 2. `serve` loads config, sets up a JSON `slog` logger on stderr, and calls `app.Run`, cancelling its context on SIGINT or SIGTERM.
4. **`internal/config`.** `Load` and `LoadSecrets` exactly as architecture §3.1 and §2.
   - `Load` creates the data directory with mode `0700` if missing.
   - `Load` returns an error when `OUTREACH_ADDR` is not a loopback address (`127.0.0.0/8`, `::1` or `localhost`).
   - `LoadSecrets` parses `KEY=value` lines, ignoring blank lines and `#` comments. A missing file gives empty secrets and no error. A file readable by group or others returns an error naming the fix (`chmod 600`).
5. **`internal/clock`.** `Clock`, `Real`, `Fake`, `NewFake`, `Advance`. `Fake` is safe for concurrent use.
6. **`internal/app`.** `func Run(ctx context.Context, cfg config.Config) error` calls `build` in `wire.go`, logs that it started, and blocks until the context ends. `wire.go` holds `type App struct{}` and `func build(ctx context.Context, cfg config.Config) (*App, error)`, with a header comment stating it is an append-only registry: each task adds its own constructor call, job handlers and schedules, and never reorders existing lines.
7. **`.github/workflows/ci.yml`.** One job named `verify`, on `pull_request` and on `push` to `main`, on `ubuntu-latest`: check out, set up Go from `go.mod`, run `make verify`, then `GOOS=darwin GOARCH=arm64 go build ./...`.
8. **`README.md`.** What the project is in three sentences, how to build and run, and links to the PRD and architecture.

## Interfaces
- **Consumes:** nothing.
- **Produces:** `config.Config`, `config.Load`, `config.Secrets`, `config.LoadSecrets`, `clock.Clock`, `clock.Real`, `clock.Fake`, `clock.NewFake`, `(*clock.Fake).Advance`, `app.Run`, the `make verify` target, and the CI check named `verify`.

## Constraints
- Standard library only; this task adds no dependency.
- Linux CI must pass: nothing here may be macOS-only.
- No secrets, keys or real addresses in any file, including examples.

## Ownership
May edit the paths in `owns`. After this task, `internal/app/wire.go` is a shared registry file.

## Acceptance
- [ ] `make verify` is green locally and in the CI run on the PR.
- [ ] `bin/outreach version` prints a non-empty version; `bin/outreach` with no arguments exits 2.
- [ ] `TestLoadDefaultsToApplicationSupport`: with `HOME` set to a temp dir and no env, `DataDir` ends in `Library/Application Support/Outreach` and the directory exists with mode `0700`.
- [ ] `TestLoadRejectsNonLoopbackAddr`: `OUTREACH_ADDR=0.0.0.0:7878` returns an error; `127.0.0.1:9000` and `localhost:9000` are accepted.
- [ ] `TestLoadSecretsMissingFileIsEmpty` and `TestLoadSecretsRejectsWorldReadableFile` (mode `0644`).
- [ ] `TestLoadSecretsDefaults`: with only `OPENROUTER_API_KEY` set, `IMAPAddr` is `imap.gmail.com:993` and `SMTPAddr` is `smtp.gmail.com:587`.
- [ ] `TestFakeClockAdvance`.
- [ ] `TestRunReturnsWhenContextCancelled`: `app.Run` returns `nil` within one second of cancellation.

## References
[architecture §2, §3](../architecture.md#2-runtime) · [coding standards](../engineering/coding-standards.md)
