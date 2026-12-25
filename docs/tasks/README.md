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

## R8: the web app

From task CO-151 on, the plan implements [architecture-web.md](../architecture-web.md), which wins over architecture-fleet.md where they differ. What R8 changes in the constraints:

- **One service runs every agent** ("bot" is now "agent"). An agent has an ID (`ag_…`), not a slot, and there is no cap. Its database and secrets are opened only by its own instance (R8-1), and it reaches the registry only through a client bound to its own ID (R8-2).
- **The screens are a React app** in `web/` (Vite, TypeScript, Tailwind, shadcn/ui), embedded in the binary, over a JSON API in `internal/api`. Node is a build tool only. Coding rules for `web/`: coding-standards.md §10.
- **One sign-in** (`internal/auth`) on every install replaces the owner key; every data route passes through `auth.Gate` (R8-3).
- **Shared registry files** from R8: `internal/api/routes.go`, `web/src/routes.tsx`, `web/src/nav.ts`, and `cmd/outreach/main.go`'s command switch, all append-only. New shadcn/ui components may be added under `web/src/components/ui/`, never edited by another task.
- **No bridges:** the product is unusable between CO-154 and the last slice; CI stays green throughout.
- **Routing:** D1 and D2 tasks run on GitHub Copilot (`copilot-auto`), D3 and D4 on Claude ([routing.md](../agents/routing.md)).

## R9: Solid for the first send

From task CO-182 on, the plan implements [architecture-r9.md](../architecture-r9.md), which wins over the earlier documents where they differ. R8 is live and no real email has been sent yet; R9 is what must hold before one is. What R9 changes in the constraints:

- **A person presses send.** Nothing goes out without the owner's review unless the owner turned on "Send without my review" for that agent. It is off by default, and trust alone sends nothing (R9-6).
- **20 a day is the ceiling for each mail server,** and it is absolute: every message to a lead counts and is held when the day is full, replies included. It replaces "20 new contacts per day after a ramp" and the server ramp to 300 below. It is not a setting (R9-4).
- **Only a verified lead is drafted.** Verification reads the business's own site, its domain's public record, DNS and, when it is up, web search through a self-hosted SearXNG. The model can lower a verdict and never raise it (R9-7).
- **Web search is the owner's accepted risk, inside fixed limits:** a small fixed list of engines, at most 3 queries a lead, one search at a time and at least 2 seconds apart, results cached 30 days, and nothing that works around a block: no captcha solving, no proxies, no rotation, no disguised user agent (R9-8).
- **A first email goes only to an attended address at a domain that receives mail** (R9-1). No connection is ever opened to a recipient's mail server to test an address.
- **The company domain never sends outreach** (R9-3). It is set at install, not on a screen.
- **Every stop is a stop,** by header, by auto-reply or in the junk folder, without the model (R9-2).
- **No migration runs without a copy first** (R9-5). Migration `0008` belongs to CO-183 and `0009` to CO-197.
- **Ownership:** tasks in one wave share no file. A few files pass from one task to a later one that depends on it, and each task file says so: `internal/store/schema_test.go`, the end-to-end harness files, `docker-compose.yml` with its test, and `cmd/outreach/serve.go` with `internal/app/build.go`.
- **Shared registry files** are as in R8, with `internal/settings/defaults.go`.
- **Routing:** D4 tasks run on `claude-xhigh` and every other task on `claude-high`. Copilot's quota is used up, so `copilot-auto` is not used ([routing.md](../agents/routing.md)).
- **Never the owner's details:** the repo is public. No task, test, fixture or document names the owner's domain, the server's address or the provider.

## R10: Ready for real replies

From task CO-203 on, the plan implements [architecture-r10.md](../architecture-r10.md), which wins over the earlier documents where they differ. Every R9 rule above still holds. R9 made the first send safe; R10 is what must hold once people answer and the owner works leads by hand. What R10 changes in the constraints:

- **A lead the owner moved to Replied or later, or out of the pipeline, gets no automatic follow-up** (R10-1). It is not a suppression.
- **The owner can add to the shared do-not-contact list.** Entries are permanent, as every entry is, and every agent honours them at send time.
- **Follow-ups are replies in email 1's thread,** decided when each is sent. No email carries "Re:" unless it really answers one the agent sent.
- **A Sent copy never changes a send** (R10-2): not its outcome, not its count, and never a retry. Gmail mailboxes get none.
- **Mail that belongs to no lead is never stored** (R10-3). Its alert holds a count and the mailbox, nothing from the mail.
- **A note is the owner's own words in the action log,** permanent, and logged nowhere.
- **No migration.** No R10 task adds a table, a column or a setting.
- **Ownership:** tasks in one wave share no file but the shared registries. `web/src/routes/leads/Lead.tsx` passes from CO-203 to CO-209. Tests in `internal/api` share one package, so a new test helper carries its task's own word in its name.
- **Shared registry files** are as in R9, with `internal/actionlog/types.go`.
- **Routing:** every task runs on `claude-high`; none is D4 ([routing.md](../agents/routing.md)).
- **Never the owner's details,** as in R9.

## R11: A new look

From task CO-213 on, the plan implements [architecture-r11.md](../architecture-r11.md), which wins over architecture-web.md §10 and coding-standards.md §10 where they differ. Every R10 rule above still holds. R11 restyles the web app from the mockups in `design/web-r11/` (owner decision 2026-12-25) and changes nothing else. What R11 changes in the constraints:

- **No API change.** No R11 task touches `internal/`. A screen may read a second existing route, never a new one, and shows only fields the API already gives.
- **The design's rules** (coding-standards §10) change as architecture-r11 §9 says: one accent-coloured primary button per screen; the accent also on navigation state, count badges and step numbers; small icons in tinted squares on metric cards. The rest stand.
- **The server decides,** as before: a figure is coloured by the server's tone or a fixed meaning, never by a threshold the browser computes. Text from a lead, a site or a model is text; the agent ID comes from `agentOf`; secrets stay write-only.
- **No other product's name, logo, copy or colour** in code, mockups or screenshots.
- **Ownership:** tasks in one wave share no file but the shared registries. CO-213 is alone in wave 64 and adds `group` to the existing `nav.ts` entries, the one edit that is not an append. CO-220 (the inbox) is in wave 66 because it uses `DraftedAnswer`, which CO-217 moves out of `Lead.tsx`. CO-221 is alone in wave 67 and may touch any screen.
- **Shared registry files** are `web/src/routes.tsx` and `web/src/nav.ts`, append-only.
- **Screens are proved by screenshots** at 1440 px light and dark and at 390 px in every PR; logic that is easy to get wrong has a named Vitest test.
- **Routing:** every task runs on `claude-high` ([routing.md](../agents/routing.md)).
- **Never the owner's details,** as in R9.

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
| CO-069 | Measure lead supply for the owner's first non-website brief | R4 | 24 | D3 | 064 |
| CO-070 | R4 schema and shared names | R4 | 24 | D4 | 064 |
| CO-071 | The brief and starting point reach the bot; the fleet's search shapes | R4 | 24 | D3 | 064 |
| CO-072 | Designs for brief, strategy and evidence | R4 | 24 | D2 | 064 |
| CO-073 | Read one public page safely | R4 | 24 | D3 | 064 |
| CO-074 | The strategist: propose, edit, dictate, approve | R4 | 25 | D4 | 070, 071 |
| CO-075 | Evidence from the lead's own site | R4 | 25 | D3 | 070, 073 |
| CO-076 | Scoring against the brief, with evidence | R4 | 25 | D3 | 070, 071 |
| CO-077 | Drafting and the fact check use the evidence | R4 | 25 | D4 | 070, 071 |
| CO-078 | ~~The search container and the fleet's search API~~ (dropped after CO-069: no web search in R4) | R4 | 25 | D3 | 069, 071 |
| CO-079 | Page reading as a lead source | R4 | 26 | D3 | 069, 070, 071, 073, 075 |
| CO-080 | Brief, Strategy and evidence on screen | R4 | 26 | D2 | 072, 074 |
| CO-083 | Overture Maps places as a lead source | R4 | 26 | D3 | 069, 070 |
| CO-081 | The fleet shows each bot's strategy | R4 | 26 | D2 | 070, 071, 072 |
| CO-084 | The strategist, campaigns and screens use Overture places | R4 | 27 | D3 | 074, 079, 080, 083 |
| CO-082 | Owner guide and lead-sources runbook | R4 | 28 | D2 | 080, 084 |
| CO-089 | R4 end to end | R4 | 29 | D3 | 074, 075, 076, 077, 079, 080, 081, 082, 083, 084 |
| CO-090 | Social publishing schema | R5 | 30 | D4 | 089 |
| CO-091 | Publishing names: settings, config, action types and summary fields | R5 | 30 | D4 | 089 |
| CO-092 | The Publisher interface, the Postiz channel and a fake Postiz | R5 | 30 | D3 | 089 |
| CO-093 | Designs for posts, publishing connections and the fleet's Publishing screen | R5 | 30 | D2 | 089 |
| CO-094 | The social publishing runbook, and Postiz's facts confirmed | R5 | 30 | D2 | 089 |
| CO-095 | Posts: the store, the rules a post must pass, and the owner's decisions | R5 | 31 | D3 | 090, 091 |
| CO-096 | The safety guard publishes posts | R5 | 31 | D4 | 090, 091 |
| CO-097 | Postiz in the Compose stack, created but not started | R5 | 31 | D3 | 094 |
| CO-098 | The bot's Postiz key and networks on the Connections screen | R5 | 31 | D4 | 091, 092, 093 |
| CO-099 | The weekly batch: planning and drafting posts | R5 | 32 | D3 | 095 |
| CO-106 | The unresolved-send alert handles posts (micro-task, from CO-096) | R5 | 31 | D3 | 096 |
| CO-107 | A hand-off is recorded even when the owner edited the post mid-flight (micro-task, from CO-100) | R5 | 33 | D3 | 100 |
| CO-108 | The publisher on its own host name, so bot pages can't read its cookies (from CO-104) | R5 | 33 | D4 | 104 |
| CO-100 | Posts go out through the guard | R5 | 32 | D4 | 092, 095, 096, 098, 106 |
| CO-101 | Postiz reports back: outcomes and stopped networks | R5 | 32 | D3 | 092, 095, 098 |
| CO-102 | The fleet turns publishing on and off and sets up networks | R5 | 32 | D3 | 094, 097 |
| CO-103 | Posts on screen: the week's batch, published posts and networks on Channels | R5 | 32 | D3 | 093, 095, 096, 098 |
| CO-104 | The fleet's Publishing screen and the publisher's port | R5 | 33 | D4 | 093, 102 |
| CO-105 | Posts on the fleet screen: summary counts and Needs you | R5 | 33 | D2 | 091, 095 |
| CO-109 | R5 end to end | R5 | 34 | D3 | 090, 091, 092, 093, 094, 095, 096, 097, 098, 099, 100, 101, 102, 103, 104, 105, 108 |
| ID | Title | Release | Wave | Difficulty | Depends on |
|---|---|---|---|---|---|
| CO-110 | The browser environment image | R6 | 36 | D3 | 109 |
| CO-111 | Fleet schema for environments, accounts and shared caps | R6 | 36 | D4 | 109 |
| CO-112 | Signals, message actions and the shapes both sides share | R6 | 36 | D4 | 109 |
| CO-113 | Designs for environments, remote sign-in and social approvals | R6 | 36 | D2 | 109 |
| CO-114 | Turn-taking: one lease per environment | R6 | 36 | D4 | 109 |
| CO-115 | Browser containers on their own networks | R6 | 37 | D4 | 110 |
| CO-116 | The fleet drives a browser | R6 | 37 | D3 | 110, 112 |
| CO-117 | The shared lists take handles, and the fleet's check knows accounts | R6 | 37 | D4 | 111, 112 |
| CO-118 | The guard for browser channels | R6 | 37 | D4 | 112 |
| CO-119 | A bot's browser channel | R6 | 37 | D4 | 112 |
| CO-120 | LinkedIn's pages | R6 | 38 | D4 | 116 |
| CO-143 | The browser's automation port needs its key (micro-task, from CO-115) | R6 | 38 | D4 | 110, 115, 116 |
| CO-144 | A comment goes only on a post by the checked person (micro-task, from CO-121) | R6 | 40 | D4 | 120, 121 |
| CO-121 | The fleet runs environments and serves the browser API | R6 | 38 | D4 | 111, 114, 115, 116, 117, 143 |
| CO-122 | Finding people by their posts | R6 | 38 | D3 | 112, 119 |
| CO-123 | Drafts for comments, connection requests and messages | R6 | 38 | D4 | 112, 118 |
| CO-124 | The remote sign-in runbook | R6 | 38 | D2 | 110, 113, 115 |
| CO-125 | Environments on the fleet's screens | R6 | 39 | D3 | 113, 120, 121 |
| CO-126 | A bot sends and reads on LinkedIn | R6 | 39 | D4 | 118, 119, 122, 123 |
| CO-127 | Social work on a bot's screens | R6 | 39 | D2 | 113, 119, 122, 123 |
| CO-128 | The remote view, behind the owner key | R6 | 40 | D4 | 113, 115, 121, 125 |
| CO-129 | R6 end to end | R6 | 41 | D3 | 110, 111, 112, 113, 114, 115, 116, 117, 118, 119, 120, 121, 122, 123, 124, 125, 126, 127, 128, 143, 144 |
| ID | Title | Release | Wave | Difficulty | Depends on |
|---|---|---|---|---|---|
| CO-130 | Improvement tables, action types and the suggestions count | R7 | 42 | D4 | 129 |
| CO-131 | Designs for comparison, experiments, quality and suggestions | R7 | 42 | D2 | 129 |
| CO-132 | Counts, rates and how sure they are | R7 | 42 | D3 | 129 |
| CO-133 | Experiments follow each campaign's angles | R7 | 43 | D3 | 130, 132 |
| CO-134 | The suggestion register keeps only suggestions with evidence | R7 | 43 | D3 | 130, 132 |
| CO-135 | Campaigns compared side by side | R7 | 43 | D2 | 131, 132 |
| CO-136 | The Quality screen | R7 | 43 | D2 | 131, 132 |
| CO-137 | Applying a suggestion, only on the owner's word | R7 | 44 | D4 | 130, 134 |
| CO-138 | The weekly review, and suggestions from experiments | R7 | 44 | D3 | 130, 132, 133, 134 |
| CO-139 | The Experiments screen | R7 | 44 | D2 | 131, 132, 133 |
| CO-140 | Suggestions waiting, on Overview and the fleet screen | R7 | 44 | D2 | 130, 134 |
| CO-141 | Model-written suggestions, a new brief for a step or a new angle to try | R7 | 45 | D3 | 132, 133, 134, 138 |
| CO-142 | The Suggestions screen with the weekly review, evidence and Apply | R7 | 45 | D2 | 131, 132, 134, 137, 138 |
| CO-145 | Main builds again, one resultsService in web (micro-task, from CO-135 and CO-136) | R7 | 44 | D1 | 135, 136 |
| CO-146 | One social-draft validator for drafting and the approval screen (follow-up #395) | R7 | 47 | D2 | 123, 127 |
| CO-147 | The pool e2e no longer flakes (follow-up #351) | R7 | 47 | D3 | 064 |
| CO-148 | One forged report no longer pauses the whole mail server (follow-up #213) | R7 | 48 | D4 | 057, 063, 147 |
| CO-150 | CI's e2e package fits its time limit (micro-task) | R7 | 47 | D1 | 149 |
| CO-149 | R7 end to end | R7 | 46 | D3 | 130, 131, 132, 133, 134, 135, 136, 137, 138, 139, 140, 141, 142 |
| CO-151 | Sign-in: one owner account, sessions and the gate | R8 | 47 | D4 | 149 |
| CO-172 | Faster CI: parallel jobs, docs-only PRs skip the Go suite (micro-task) | R8 | 47 | D2 | 149 |
| CO-173 | Agents list oldest first, so the fleet test stops flaking (micro-task, from CO-154) | R8 | 47 | D1 | 154 |
| CO-174 | The Mastodon callback follows the Postiz public address (micro-task, from CO-160) | R8 | 50 | D1 | 160 |
| CO-175 | Publishing works on a server deployed by Dokploy (from CO-160) | R8 | 50 | D3 | 160 |
| CO-176 | The API client refuses a path that normalises to another (micro-task, from CO-158) | R8 | 50 | D1 | 152 |
| CO-177 | The campaign screen does everything today's campaign form does (from CO-169) | R8 | 52 | D3 | 161, 169 |
| CO-178 | One agent's Overview can pause and resume its sending (micro-task, from the parity review) | R8 | 52 | D1 | 156 |
| CO-179 | Approvals shows the evidence email 1 is built on (follow-up #480) | R8 | 54 | D2 | 157 |
| CO-180 | The lead page can stop contact and send the owner's own answer (follow-up #490) | R8 | 54 | D3 | 158 |
| CO-181 | The Needs list answers an empty list, never null (micro-task, found on the live install) | R8 | 54 | D1 | 156 |
| CO-200 | Main builds again, one leadsFixture.address in the API tests (micro-task, from CO-191 and CO-198) | R9 | 58 | D1 | 191, 198 |
| CO-201 | The Connections screen states the pause thresholds the code uses (micro-task, from CO-194) | R9 | 59 | D1 | 186 |
| CO-202 | A lead the owner marked real meets the campaign's minimum score (micro-task, from CO-195) | R9 | 60 | D2 | 195 |
| CO-152 | The web app scaffold: React, Tailwind, the shell and sign-in screens | R8 | 48 | D3 | 172 |
| CO-153 | The JSON API: conventions, the agent resolver and serving the app | R8 | 47 | D3 | 149 |
| CO-154 | The cut-over, part 1: agents by ID, in-process registry client | R8 | 48 | D4 | 153 |
| CO-155 | The cut-over, part 2: one service runs every agent | R8 | 49 | D4 | 151, 152, 154 |
| CO-156 | Overview, Needs you and Agents | R8 | 50 | D3 | 155 |
| CO-157 | Approvals | R8 | 50 | D3 | 155 |
| CO-158 | Inbox, Leads and a lead | R8 | 50 | D3 | 155 |
| CO-159 | Channels and connections, secrets write-only | R8 | 50 | D4 | 155 |
| CO-160 | Server install and Postiz access | R8 | 50 | D3 | 155 |
| CO-161 | Campaigns, a campaign and campaigns compared | R8 | 50 | D2 | 155 |
| CO-162 | Posts | R8 | 50 | D2 | 155 |
| CO-163 | Brief, Strategy and the strategy editor | R8 | 50 | D3 | 155 |
| CO-164 | Costs, System and an agent's settings | R8 | 50 | D2 | 155 |
| CO-165 | Experiments, Quality and Suggestions | R8 | 50 | D2 | 155 |
| CO-166 | Browsers, one browser and the remote view | R8 | 50 | D3 | 155 |
| CO-167 | Publishing, Resources and account settings | R8 | 50 | D2 | 155 |
| CO-168 | First run and a new agent | R8 | 51 | D3 | 156, 159, 163 |
| CO-169 | The e2e suite drives the JSON API | R8 | 52 | D3 | 156–168 |
| CO-170 | Remove the old screens | R8 | 53 | D2 | 169 |
| CO-171 | R8 end to end | R8 | 53 | D3 | 169 |
| CO-182 | Unattended addresses never become a contact | R9 | 55 | D3 | 181 |
| CO-184 | A header unsubscribe, or a stop in an auto-reply, is a stop | R9 | 55 | D4 | 181 |
| CO-185 | Jobs survive a restart, wait out the budget and say when they die | R9 | 55 | D4 | 181 |
| CO-186 | Sending failures are told apart, and a mailbox pauses sooner | R9 | 55 | D4 | 181 |
| CO-187 | Backups: nightly, before a migration, and the do-not-contact list | R9 | 55 | D3 | 181 |
| CO-188 | The guard: the company domain never sends, and the owner alert is its own action | R9 | 55 | D4 | 181 |
| CO-196 | Nothing sends without a person unless the owner says so | R9 | 55 | D4 | 181 |
| CO-183 | A first email goes only to a domain that receives mail | R9 | 56 | D4 | 182, 187 |
| CO-189 | Reading survives a bad message, reads the junk folder and tells a delay from a bounce | R9 | 56 | D3 | 184 |
| CO-190 | The ceiling of 20: every message counts and is held, replies included | R9 | 56 | D4 | 186, 188 |
| CO-193 | Safe headers, a clean stop and bounded containers | R9 | 56 | D2 | 185, 188 |
| CO-192 | Alerts reach the owner by email | R9 | 57 | D4 | 185, 186, 188, 189 |
| CO-197 | Every lead is verified before it is drafted | R9 | 57 | D4 | 183, 196 |
| CO-191 | Imported and hand-added leads are checked, scored and explained | R9 | 58 | D3 | 183, 197 |
| CO-198 | Verdicts on screen, and the owner decides the unsure ones | R9 | 58 | D4 | 183, 197 |
| CO-199 | Web search for verification: the SearXNG service and the Searcher | R9 | 58 | D4 | 188, 193, 197 |
| CO-194 | The go-live runbook for R8, and company mail beside outreach mail | R9 | 59 | D2 | 187, 188, 190, 192, 193, 196, 198, 199 |
| CO-195 | R9 end to end | R9 | 59 | D3 | 182–193, 196–199 |
| CO-203 | A stage change by the owner stops the lead's follow-ups | R10 | 61 | D2 | 202 |
| CO-204 | The owner adds addresses and domains to the do-not-contact list | R10 | 61 | D3 | 202 |
| CO-205 | Follow-ups are replies in email 1's thread | R10 | 61 | D3 | 202 |
| CO-207 | Mail that matches no lead raises one alert a day | R10 | 61 | D2 | 202 |
| CO-208 | Replies by step on the campaign screen | R10 | 61 | D2 | 202 |
| CO-206 | A copy of each sent email in the Sent folder | R10 | 62 | D3 | 207 |
| CO-209 | A note on a lead | R10 | 62 | D2 | 203 |
| CO-210 | The Leads list downloads as a CSV file | R10 | 62 | D2 | 203 |
| CO-211 | R10 end to end | R10 | 63 | D3 | 203–210, 212 |
| CO-212 | The owner reads alerts in the web app | R10 | 63 | D2 | 206, 207 |
| CO-213 | The new look's foundation: tokens, the shell and the shared components | R11 | 64 | D3 | 212 |
| CO-214 | The overviews and Needs you in the new look | R11 | 65 | D2 | 213 |
| CO-215 | Campaigns in the new look: tabs and the sequence timeline | R11 | 65 | D3 | 213 |
| CO-216 | Channels and Connections in the new look: email and mailbox health | R11 | 65 | D2 | 213 |
| CO-217 | Leads and a lead in the new look, and the filters that forget | R11 | 65 | D2 | 213 |
| CO-218 | Approvals in the new look | R11 | 65 | D2 | 213 |
| CO-219 | Sign-in, setup and first run in the new look | R11 | 65 | D2 | 213 |
| CO-220 | The inbox in three panes | R11 | 66 | D3 | 217 |
| CO-221 | Every screen in the new look: the screenshot pass | R11 | 67 | D3 | 214–220 |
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
