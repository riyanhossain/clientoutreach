# AGENTS.md — Client Outreach Bot

An outreach product anyone can run for their own work: a designer, a marketer, an engineer, an agency. Releases R0 and R1 built one bot as a single Go program that finds potential clients, drafts and sends cold email, reads replies, and records every action for a local dashboard. Version 2 (R2 onward) turned it into a fleet of bots. From R8, one `outreach` service runs any number of **agents**, each with its own ID and data. It runs on the owner's computer or a server, and the owner uses it through a signed-in web app (React over a JSON API). "The owner" means whoever installed the copy; never assume they write code. This file is for **any coding agent** working in this repo. Humans should read it too.

## Read first

| Doc | Use it for |
|---|---|
| [docs/PRD.md](docs/PRD.md) | What we're building and why |
| [docs/architecture.md](docs/architecture.md) | **Authoritative names**: packages, exported functions, tables, job kinds, action types, settings keys, routes, invariants |
| [docs/engineering/coding-standards.md](docs/engineering/coding-standards.md) | **How code must be written**, and the self-check before opening a PR |
| [docs/tasks/README.md](docs/tasks/README.md) | The plan: task index, global constraints, review focus, conflict rules |
| [docs/PRD-v2.md](docs/PRD-v2.md) and [docs/architecture-fleet.md](docs/architecture-fleet.md) | **Version 2, the fleet:** up to five bots, each in its own container, and the authoritative names for the fleet service |
| [design/README.md](design/README.md) | Where the designs live. Before R8 the screens were server-rendered; from R8 the approved look is in `design/web/` |
| [docs/architecture-web.md](docs/architecture-web.md) and [design/web/](design/web/) | **R8, the web app:** one service runs every agent, the JSON API, the React app, sign-in; the approved R8 mockups. Wins over the fleet docs where they differ |
| [docs/agents/](docs/agents/) | Routing, the PM playbook, brief templates |
| `docs/tasks/CO-xxx-*.md` | **Your task spec**: Target, Change, Interfaces, Constraints, Ownership, Acceptance |

## Golden rules

1. **One task, owned paths only.** Edit only the paths listed under `owns` in your task file, plus the shared registry files (architecture §3). If you need a change elsewhere, stop and `ask` the coordinator.
2. **Names come from architecture.md.** Don't invent or rename packages, exported functions, tables, columns, job kinds, action types or settings keys. If a name you need is missing, ask.
3. **Tests first.** Write the failing test, make it pass, refactor. Every Acceptance item needs a test or concrete evidence.
4. **Never contact a real person or a live account.** No real email is sent, no real mailbox is read, and no real social account is touched during the build. Tests use in-process fakes. Only the owner performs a live send, following the go-live runbook (architecture §9, invariant 6).
5. **Never weaken a safety invariant** (architecture §9). Every outbound message goes through `safety.Guard`.
6. **No secrets and no real personal data in git.** Use `@example.com` addresses and example domains in code, tests and fixtures. A key or password lives only in its own bot's data volume (the secrets store, or version 1's `secrets.env`) and never appears in a page, a log, an action, an error, a URL or the fleet's database.
7. **Ask, don't guess,** when a decision would change an interface, the schema, an invariant, or another task's files.
8. **Keep it simple.** Build the simplest thing that meets Acceptance, and nothing more: no new abstractions, config options, flags, caches or dependencies the spec didn't ask for. Over-engineered PRs are sent back.
9. **Zero cost on the owner's machine.** No paid API, service or data provider. A new dependency must be free, open source, and justified in the PR. (A rented mail server is the owner's optional choice for volume, never a requirement.)
10. **Check current documentation** for every external system you touch (OpenRouter, Overpass, IMAP and SMTP libraries, Docker, launchd). APIs and limits change; don't rely on memory.
11. **Guardrails are not settings** (architecture-fleet §10). Nothing you build may let anyone turn off the opt-out line, the do-not-contact lists, the caps, the country rules or the stop-on-challenge rule.
12. **macOS and Linux.** Nothing in the product path may depend on macOS, on a desktop session, or on one Docker runtime.

## Commands

```bash
make verify          # everything CI runs: gofmt check, go vet, go test -race -timeout 20m ./..., go build ./...  (CI runs it on Linux for every PR; don't run it locally)
gofmt -l . && go vet ./... && go build ./...   # local: quick checks across the module
go test -race ./internal/<pkg>/...              # local: only the packages you changed, and their direct importers
make build           # builds bin/outreach
make run             # go run ./cmd/outreach serve, with OUTREACH_DATA_DIR=./.data
go test ./internal/<pkg>/...        # one package
go get <module>@<version>           # add a dependency; never hand-edit go.mod or go.sum
cd web && npm ci && npm run typecheck && npm test   # the React app (R8), when you touched web/
```

## Git & PR workflow

1. Branch `co-0xx/<short-slug>` from up-to-date `main` (under Orca, the worktree is already on it).
2. Commit with Conventional Commits plus the task ID: `feat(jobs): retry with backoff (CO-005)`.
3. Before opening the PR, run the local checks above for the packages you changed, plus the task's own Acceptance commands. **Don't run the full `make verify` or the whole e2e suite locally:** it loads the owner's machine, and CI runs exactly that on Linux for every PR (the Acceptance line "`make verify` is green" means CI's `verify` check). If CI fails, fix it on the branch and push again.
4. PR title `[CO-0xx] <task title>`. Fill in [the PR template](.github/pull_request_template.md): `Closes #<issue>`, the Acceptance checklist **with evidence**, and any decisions made through `ask`.
5. On a `go.sum` conflict, take `main`'s version and run `go mod tidy`. On a conflict in a shared registry file, keep both sides.

## Running under Orca (dispatched workers)

A **Claude PM** runs the project ([pm-playbook](docs/agents/pm-playbook.md)). It launches you; when your PR opens it runs the merge gate (CI, `owns`, mergeability); there are no review agents. When the gate passes it merges. When something fails it sends the fix back to you or to a fix agent.

- The injected preamble is authoritative: use exactly its Task ID, Dispatch ID and commands.
- Send heartbeats at the preamble's cadence. Check coordinator messages at natural checkpoints and right before finishing.
- Use the preamble's `ask` for blocking questions. Never open an interactive prompt the coordinator can't answer.
- Finish with **exactly one** `worker_done`: a three-sentence summary, `--outcome succeeded|failed`, `--files-modified` and the PR URL as the report. Then stop.

**Ask the coordinator when:** you need to edit outside `owns`; the schema or an exported interface must change; an external fact contradicts architecture.md; or an Acceptance item can't be met as written.

## Useful skills (Claude Code)

`superpowers:test-driven-development`, `superpowers:verification-before-completion`, `superpowers:systematic-debugging`, `ecc:golang-patterns`, `ecc:golang-testing`, `frontend-design:frontend-design` (dashboard screens).
