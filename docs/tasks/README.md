# Client Outreach Bot — Implementation Plan (R0 and R1)

> **For agentic workers:** this plan is executed by the `/outreach-pm` skill through Orca. Each task is one file in this folder, one GitHub issue, one branch and one pull request. Your brief is your task file plus [AGENTS.md](../../AGENTS.md).

**Goal:** a single Go program that runs on the owner's Mac, finds small businesses with weak websites, sends approved cold-email sequences from a Gmail alias, handles replies, and shows every action on a local dashboard.

**Architecture:** one process (`outreach serve`) runs a SQLite-backed job queue, a loopback-only web dashboard, and channel adapters. Every outbound message passes through one safety guard, and every action is one row in an append-only log that the dashboard reads. Full detail: [architecture.md](../architecture.md).

**Tech stack:** Go (standard library first), SQLite through a pure-Go driver, `html/template` with htmx, IMAP and SMTP for Gmail, OpenRouter for the model, launchd to keep it running.

**Spec:** [PRD.md](../PRD.md). This plan covers PRD releases 0 (Foundation) and 1 (Email outreach). Releases 2 to 4 are planned after release 1 is live.

## Version 2: the fleet (R2 onward)

From task CO-031 on, the plan implements [PRD-v2.md](../PRD-v2.md), with names from [architecture-fleet.md](../architecture-fleet.md). Version 2 replaces version 1's releases 2 to 4 with: R2 the fleet, R3 email in volume, R4 any niche with a strategy, R5 social publishing, R6 browser channels, R7 improvement tools. Only R2 has task files so far.

What version 2 changes in the constraints below:

- **A product for anyone:** the person running it may be a designer or a marketer. Nothing may need a file edited or a command typed after the install line, and no screen may use container names, variable names or file paths.
- **macOS and Linux,** Intel/AMD and ARM, with any Docker runtime. Nothing in the product path may depend on macOS or on one runtime.
- **Guardrails are not settings:** nothing turns off the opt-out line, the do-not-contact lists, the caps, the country rules or the stop-on-challenge rule.
- **Secrets are write-only:** a key or password is typed on screen, stored in its own bot's volume, and never shown, logged or sent anywhere else.
- **Cost:** a rented server and domains for mail are optional, for volume. Everything on the owner's machine is free and open source.
- **One container per bot,** each running the existing service with its own database. A bot never reads another bot's data.
- **Ask the fleet first:** with a fleet configured, nothing is sent without the fleet's "allowed" for that message; if the fleet cannot be reached, nothing is sent.
- **Shared registry files** now also include `internal/settings/defaults.go` (each task appends the `lookupKey` cases for its own architecture-fleet §8 keys), and `internal/fleet/web/routes.go` and `internal/fleet/app/wire.go` once CO-036 and CO-037 create them.
- **Standalone still works:** an instance with no fleet configured behaves exactly as version 1, and every version 1 test keeps passing.

R2's review focus, each pinned in the task named:

| Condition | Expected behaviour | Pinned in |
|---|---|---|
| The fleet service is down or slow | No bot sends; sending resumes without a burst | CO-034, CO-039 |
| Two bots claim the same person in the same second | Exactly one holds it | CO-033 |
| A stop request arrives between a bot's check and its send | The send is still blocked | CO-034 |
| A container runs in UTC while the owner is in another zone | Working hours follow the owner's zone; a missing zone is refused at start | CO-031 |
| A bot's container is stopped or its summary is stale | The fleet screen shows that state and dashes, never zeros or old figures as current | CO-037 |
| A key or password is typed into a screen | It never appears in a page, a log, an action, an error, a URL or the fleet's database | CO-040, CO-041 |
| The installer runs on a machine without Docker, or runs twice | It says how to get Docker on that system and stops; a second run changes no data | CO-038 |

## Global constraints

Every task's requirements include these.

- **Zero cost** apart from model usage: no paid API, service, data provider or proxy.
- **Local only:** the server binds to loopback; the database and secrets stay in the data directory.
- **Go, one binary:** no runtime besides the binary; dashboard assets are embedded.
- **Approve before send** is the default for everything outbound. Reading, hunting, scoring and drafting are automatic.
- **Email caps:** 20 new contacts per day after a ramp from 5 over 21 days; follow-ups on top.
- **Three-step email sequence:** day 0, day 4, day 10. Any reply stops it.
- **Every email** carries a plain opt-out line and the owner's real name and business address, appended by code. Plain text only. No tracking pixels, no link tracking.
- **Contact addresses** come only from what a business publishes on its own site. No guessing.
- **Target markets:** the 35 countries in PRD §5.1. Cold email is `on` for US; `published_only` for CA, AU, NZ; `off` for all 31 European countries until CO-025 verifies each.
- **Do-not-contact is permanent** and covers the person on every channel and, for a business, its whole email domain. An uncertain match blocks the send.
- **The bot reads only its own mail:** messages addressed to the alias, and the owner's sent replies in threads the bot started.
- **No live sends during the build.** Tests use in-process fakes. The owner performs the first live send.
- **Stated facts only:** drafts use facts from the owner profile and stored observations about the lead.
- **Model budget:** default $1.00 per day; when reached, drafting pauses and the dashboard says so.
- **Outreach language:** English.

## Review focus

Five failure modes the PRD implies but does not spell out. Each is pinned by a test in the task that owns the code.

| # | Condition | Expected behaviour | Pinned in |
|---|---|---|---|
| 1 | The computer sleeps for hours or days, possibly mid-send | On wake, each schedule runs once, sends resume at the normal pace with no burst, and a send interrupted between intent and confirmation is shown to the owner, never retried | CO-005, CO-012, CO-020 |
| 2 | Two unrelated businesses share a free-mail domain (`gmail.com`), or one business appears under `http://www.` and `https://` forms | Free-mail domains never merge leads and are never suppressed as a domain; URL forms of one site merge into one lead | CO-011, CO-012 |
| 3 | The model returns malformed JSON, an empty reply, a refusal, or a draft containing a fact that is in neither the profile nor the observations | The job retries, then escalates to the owner; nothing unparsed or unsupported reaches the approval queue as sendable | CO-006, CO-015, CO-018 |
| 4 | A site being checked redirects to a private address, serves a huge or endless body, or is not HTML | The check is bounded in time and size, refuses private and loopback addresses, and records `unreachable` instead of failing the job | CO-013 |
| 5 | A reply comes from a different address than the one emailed, or the owner answers the lead by hand from their phone | The reply is matched by thread headers, then by domain; the sequence stops either way; a hand-sent owner message marks the lead as handled by the owner | CO-019, CO-020, CO-021 |

## Task index

| ID | Title | Release | Wave | Difficulty | Depends on |
|---|---|---|---|---|---|
| CO-001 | Scaffold, config, clock and CI | R0 | 0 | D2 | — |
| CO-002 | Database, migrations and schema | R0 | 1 | D4 | 001 |
| CO-003 | Action log | R0 | 2 | D2 | 002 |
| CO-004 | Settings, owner profile and countries | R0 | 2 | D2 | 002 |
| CO-007 | Alerts and desktop notifications | R0 | 2 | D1 | 002 |
| CO-005 | Job queue and schedules | R0 | 3 | D3 | 003 |
| CO-006 | Model client, call log and budget | R0 | 3 | D3 | 003, 004 |
| CO-008 | Dashboard shell, System, Costs, pause | R0 | 4 | D2 | 004, 005, 006 |
| CO-028 | Settings changes share a transaction with their action row | R0 | 5 | D4 | 004, 008 |
| CO-009 | Settings, profile and country screens | R0 | 6 | D2 | 008, 028 |
| CO-010 | Serve command, uptime and launchd service | R0 | 5 | D3 | 007, 008 |
| CO-019 | Channel interfaces and email channel | R1 | 1 | D4 | 001 |
| CO-011 | Leads, identities and pipeline | R1 | 3 | D3 | 003 |
| CO-025 | Country email rules | R1 | 3 | D3 | 004 |
| CO-027 | Message store and body rules | R1 | 3 | D2 | 002, 004 |
| CO-012 | Safety guard | R1 | 4 | D4 | 004, 007, 011 |
| CO-013 | Site check | R1 | 4 | D3 | 005, 011 |
| CO-014 | Map-data lead source | R1 | 4 | D3 | 005, 011 |
| CO-017 | Approval queue | R1 | 4 | D3 | 003, 004, 027 |
| CO-015 | Scoring | R1 | 5 | D2 | 006, 013 |
| CO-016 | Campaigns, variants and enrolment | R1 | 5 | D3 | 005, 012 |
| CO-022 | Overview and Leads screens | R1 | 5 | D2 | 008, 011, 012, 013, 017 |
| CO-018 | Drafting | R1 | 6 | D3 | 006, 013, 016, 017, 027 |
| CO-020 | Sequence runner and sender | R1 | 6 | D4 | 005, 012, 016, 017, 019, 027 |
| CO-021 | Inbox: replies and classification | R1 | 6 | D3 | 006, 007, 012, 016, 017, 019, 027 |
| CO-024 | Campaign and channel screens | R1 | 6 | D2 | 008, 014, 016, 019 |
| CO-023 | Approvals and Inbox screens | R1 | 7 | D2 | 008, 017, 021 |
| CO-029 | Screens show the cap safety enforces | R1 | 7 | D4 | 012, 022, 024 |
| CO-030 | Emails show the owner's name as the sender | R1 | 7 | D4 | 019, 020 |
| CO-031 | Run an instance in a container | R2 | 9 | D3 | 026 |
| CO-033 | Fleet store, shared lists and internal API | R2 | 9 | D4 | 026 |
| CO-032 | Bot name, goal and the instance's fleet API | R2 | 10 | D3 | 031, 033 |
| CO-034 | The safety guard asks the fleet before every send | R2 | 10 | D4 | 031, 033 |
| CO-035 | Container control and resource sampling | R2 | 10 | D3 | 033 |
| CO-036 | The fleet service and bot lifecycle | R2 | 11 | D3 | 032, 033, 035 |
| CO-037 | Fleet screens | R2 | 12 | D2 | 036 |
| CO-038 | One-line install on macOS and Linux, the Compose stack and the upgrade | R2 | 12 | D3 | 036 |
| CO-040 | Keys, passwords and connections on screen | R2 | 11 | D4 | 032 |
| CO-042 | The goal's last stage on every screen | R2 | 11 | D1 | 032 |
| CO-041 | First run and starting points | R2 | 13 | D2 | 037, 040 |
| CO-043 | Each bot holds only its own token | R2 | 14 | D4 | 038, 041 |
| CO-044 | Only the owner's browser opens the dashboards | R2 | 15 | D4 | 043 |
| CO-039 | Fleet end to end | R2 | 16 | D3 | 034, 037, 038, 040, 041, 043, 044 |
| CO-045 | A lapsed hold lets the waiting bot write after all (follow-up #150) | R3 | 17 | D4 | 039 |
| CO-046 | The fleet's own row shows its CPU and memory (follow-up #153) | R3 | 17 | D1 | 039 |
| CO-047 | Drafts can't name an unapproved site without a link (follow-up #76) | R3 | 17 | D2 | 039 |
| CO-048 | companies_only sends only to a lead that is clearly a company (follow-up #61) | R3 | 17 | D4 | 039 |
| CO-049 | Sending pool schema and mailbox register | R3 | 18 | D4 | 048 |
| CO-050 | DNS preflight and blocklist lookups | R3 | 18 | D3 | 048 |
| CO-051 | Bounce reports say why | R3 | 18 | D3 | 048 |
| CO-052 | The mail-server runbook | R3 | 18 | D2 | 048 |
| CO-053 | Designs for mailboxes, preflight, trust and spot checks | R3 | 18 | D2 | 048 |
| CO-054 | Trusted campaigns and spot checks | R3 | 19 | D4 | 049 |
| CO-055 | Caps, ramp and pacing per mailbox | R3 | 19 | D4 | 049 |
| CO-056 | The email channel sends and reads per mailbox | R3 | 19 | D4 | 049, 051 |
| CO-057 | Mailbox health, pauses and preflight | R3 | 19 | D4 | 049, 050 |
| CO-058 | Sequences spread across the pool | R3 | 20 | D4 | 055, 056 |
| CO-059 | The inbox reads every mailbox and feeds health | R3 | 20 | D3 | 054, 056, 057 |
| CO-060 | A second model pass checks every fact | R3 | 20 | D3 | 054 |
| CO-061 | Mailboxes and preflight on screen | R3 | 21 | D4 | 053, 055, 056, 057, 058, 059 |
| CO-062 | Trust and spot checks on screen | R3 | 20 | D2 | 053, 054 |
| CO-063 | One mail server shared by the fleet | R3 | 22 | D4 | 055, 061 |
| CO-064 | R3 end to end | R3 | 23 | D3 | 058, 059, 060, 061, 062, 063 |
| CO-065 | Messages carry their mailbox; the pool saves each inbox cursor (micro-task) | R3 | 20 | D4 | 049 |
| CO-066 | The two-megabyte cut-off test doesn't depend on machine load (follow-up #200) | R3 | 20 | D1 | 048 |
| CO-067 | Stop requests count people, and a stop pause always returns trust to review all | R3 | 21 | D4 | 059 |
| CO-068 | The Channels screen points to Connections, never to a file | R3 | 22 | D1 | 061 |
| CO-026 | Integration pass and go-live runbook | R1 | 8 | D3 | 010, 014, 015, 018, 020, 021, 022, 023, 024, 025 |

A task's wave is one more than the highest wave among its dependencies. Tasks in the same wave can run in parallel.

## Conflict-avoidance rules for parallel agents

1. **Owned paths only.** A task edits only the globs in its `owns`. Two tasks in the same wave never own overlapping paths (`sync-issues.mjs` warns if they do).
2. **Shared registry files are append-only:** `go.mod`, `go.sum`, `internal/app/wire.go`, `internal/web/routes.go`, `internal/web/nav.go`. Add your lines; never reorder or rewrite others'. On a merge conflict, keep both sides.
3. **One migration task at a time.** CO-002 ships the whole R0–R1 schema in the first migration. No other R0 or R1 task adds a migration; if you think you need a column, `ask`.
4. **Names are frozen** once CO-002 merges. Additions go through an `ask` and a docs PR to architecture.md.
5. **Wiring belongs to the task that builds the package.** Each task appends its own constructor call, job handlers and schedules to `internal/app/wire.go`, and its routes and navigation entry to the web registries.

## Task file template

```markdown
---
id: CO-0xx
title: Short title
milestone: R0
wave: 2
priority: P0
size: M
area: jobs
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-002]
owns: [internal/jobs/**]
---

## Context
## Target
## Change
## Interfaces
## Constraints
## Ownership
## Acceptance
## References
```

Frontmatter is one `key: value` per line; lists are `[a, b]` on one line. `reviewers` stays `[]` (no review agents).

## GitHub workflow

- `node scripts/github/sync-issues.mjs` shows what would be created; `--apply --allow-bulk-create` writes labels, milestones, one issue per task, blocked-by links and one epic per release. It is idempotent and matches issues by their `[CO-0xx]` title prefix.
- Task files are the source of truth. Change a task through a docs PR, then re-run the sync. Never edit an issue body by hand.
- `node scripts/orca/dispatch.mjs --ready` lists what can start. See [pm-playbook.md](../agents/pm-playbook.md).
