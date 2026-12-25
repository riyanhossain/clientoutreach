# Agent Routing — who builds what, with which model and effort

The Client Outreach Bot is built by a **Claude PM** that coordinates **Claude Code worker agents** through the Orca CLI, chosen per task by **difficulty**. The machine-readable source of truth is [`scripts/orca/profiles.json`](../../scripts/orca/profiles.json). Each task file names its `difficulty` and `profile` in frontmatter, and [`scripts/orca/dispatch.mjs`](../../scripts/orca/dispatch.mjs) turns that into the right `orca` flags.

**No review agents,** for tasks or docs. The gate is CI + `owns` + mergeability; when something breaks, the PM sends it to a fix agent. (Carried over from the CEC Feedback project.)

## Roster

| Role | Agent (Orca `--agent`) | Notes |
|---|---|---|
| **PM / coordinator** | `claude`, Claude Opus 5.5 @ `xhigh` | Launches implementers and fix agents, merges through the gate, manages the GitHub project. Never writes feature code ([pm-playbook.md](./pm-playbook.md)) |
| Implementer | `claude` (Claude Code) | Sonnet 5.5 for routine tasks, Opus 5.5 for everything else; the effort scales with difficulty |
| Fix agent | `claude`, at the task's profile | Takes a self-contained spec for a failing gate, on the same branch or a follow-up branch |

## Difficulty rubric

Score a task by its *worst* attribute.

| Level | Meaning | Typical signals |
|---|---|---|
| **D1 Routine** | Small, fully specified, isolated | Size S; one package; acceptance tests fully pin the behaviour; no safety or data risk |
| **D2 Standard** | Clear spec, moderate surface | Size M; builds on existing interfaces; dashboard screens; CI, docs, runbooks |
| **D3 Complex** | Cross-package, tricky runtime behaviour | Size L, or concurrency, external APIs and protocols, fetching untrusted content, model output handling |
| **D4 Critical** | Mistakes propagate or are hard to undo | Schema, the safety guard, anything that sends to a real person, delivery and idempotency semantics |

## Profiles

| Profile | Model | Effort | Use for |
|---|---|---|---|
| `claude-sonnet` | `claude-sonnet-5-5` | `high` | D1 |
| `claude-high` | `claude-opus-5-5` | `high` | D2, D3 |
| `claude-xhigh` | `claude-opus-5-5` | `xhigh` | D4 |
| `claude-max` | `claude-opus-5-5` | `max` | Escalation only |

Notes:
- The dispatcher always passes `--effort` explicitly.
- **Verify, don't assume.** After every launch, compare the receipt's `launch.requested` with `launch.effective`, and never claim a model the receipt doesn't confirm.
- The `claude-review-*` profiles exist in `profiles.json` but are not assigned to any task.

## Assignments (R0 and R1)

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (7) | CO-002 Database and schema · CO-012 Safety guard · CO-019 Email channel · CO-020 Sequence runner and sender · CO-028 Settings in transactions · CO-029 Effective cap on screens · CO-030 Sender name |
| **D3 → `claude-high`** (12) | CO-005 Job queue · CO-006 Model client · CO-010 Serve, uptime and service · CO-011 Leads · CO-013 Site check · CO-014 Map-data source · CO-016 Campaigns and enrolment · CO-017 Approval queue · CO-018 Drafting · CO-021 Inbox · CO-025 Country email rules · CO-026 Integration pass and go-live runbook |
| **D2 → `claude-high`** (10) | CO-001 Scaffold and CI · CO-003 Action log · CO-004 Settings, profile and countries · CO-008 Dashboard shell · CO-009 Settings screens · CO-015 Scoring · CO-022 Overview and Leads screens · CO-023 Approvals and Inbox screens · CO-024 Campaign and channel screens · CO-027 Message store and body rules |
| **D1 → `claude-sonnet`** (1) | CO-007 Alerts and notifications |

**Rationale for the non-obvious calls:**
- **CO-012 is D4.** Every outbound message depends on it; a bug contacts someone who opted out or sends twice.
- **CO-019 and CO-020 are D4.** They are the only code that reaches real people, and their mistakes cannot be recalled.
- **CO-025 is D3** although it is mostly a document: a wrong country mode has legal consequences, so every mode must cite an official source and default to `off` when unsure.

### Version 2, release R2: the fleet (CO-031…CO-042)

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (5) | CO-033 Fleet store, shared lists and internal API · CO-034 The safety guard asks the fleet before every send · CO-040 Keys, passwords and connections on screen · CO-043 Each bot holds only its own token · CO-044 Only the owner's browser opens the dashboards |
| **D3 → `claude-high`** (6) | CO-031 Run an instance in a container · CO-032 Bot name, goal and the instance's fleet API · CO-035 Container control and resource sampling · CO-036 The fleet service and bot lifecycle · CO-038 Compose stack, upgrade and runbook · CO-039 Fleet end to end |
| **D2 → `claude-high`** (2) | CO-037 Fleet screens · CO-041 First run and starting points |
| **D1 → `claude-sonnet`** (1) | CO-042 The goal's last stage on every screen (follow-up from CO-032) |

### Release R3: email in volume (follow-ups CO-045…CO-048, then CO-049…CO-064)

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (2) | CO-045 A lapsed hold lets the waiting bot write after all (#150): it decides when a second bot may contact a person · CO-048 companies_only sends only to a clearly company lead (#61): a wrong country rule has legal consequences |
| **D2 → `claude-high`** (1) | CO-047 Drafts can't name an unapproved site without a link (#76) |
| **D1 → `claude-sonnet`** (1) | CO-046 The fleet's own row shows its CPU and memory (#153) |

**The sending pool (CO-049…CO-064):**

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (8) | CO-049 Pool schema and register · CO-054 Trusted campaigns · CO-055 Caps per mailbox · CO-056 Email per mailbox · CO-057 Mailbox health · CO-058 Sequences spread · CO-061 Mailboxes on screen · CO-063 Fleet mail server |
| **D3 → `claude-high`** (5) | CO-050 DNS preflight and blocklists · CO-051 Bounce reasons · CO-059 Inbox every mailbox · CO-060 Fact check · CO-064 R3 end to end |
| **D2 → `claude-high`** (3) | CO-052 Mail-server runbook · CO-053 Designs · CO-062 Trust on screen |

The D4s decide who is contacted, from which address and how often, whether a draft sends without the owner, or they hold a password (CO-061).

### Release R4: any niche, with a strategy

**Workers for R4 are Antigravity agents** (owner, 2026-11-30); the PM stays Claude. Profiles by difficulty: D4 `agy-neon-xhigh` (`gemini-4-neon-xhigh`), D3 `agy-neon-high` (`gemini-4-neon-high`), D2 `agy-carbon-high` (`gemini-4-carbon-high`), D1 `agy-carbon-medium` (`gemini-4-carbon-medium`). The effort is part of each model id, so no separate `--effort` is passed. Escalation: Carbon medium → Carbon high → Neon high → Neon xhigh, then the PM asks the owner. R5 (owner, 2026-11-30), R6 and R7 (owner, 2026-12-01) follow the same routing.

**Foundational and most complex R4 tasks stay on Claude Opus** (owner, 2026-11-30): CO-070 (schema and the shared names every R4 task builds on) and CO-074 (the strategist) and CO-077 (drafting and the fact check) on `claude-xhigh`; CO-071 (the brief reaching the bot, and the shared fleet names) and CO-084 (Overture in the strategist's prompts and what an approved strategy starts) on `claude-high`. CO-083, the Overture reader, is on `agy-neon-high`. CO-078 was dropped after CO-069 (no web search in R4).


| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (3) | CO-070 R4 schema and shared names · CO-074 The strategist · CO-077 Drafting and the fact check use the evidence |
| **D3 → `claude-high`** (8) | CO-069 Measure lead supply · CO-071 The brief and starting point reach the bot · CO-073 Read one public page safely · CO-075 Evidence from the lead's own site · CO-076 Scoring against the brief · CO-078 The search container and the fleet's search API · CO-079 Web search and page reading as lead sources · CO-089 R4 end to end |
| **D2 → `claude-high`** (4) | CO-072 Designs for brief, strategy and evidence · CO-080 Brief, Strategy and evidence on screen · CO-081 The fleet shows each bot's strategy · CO-082 Owner guide and lead-sources runbook |

CO-070 is D4 because it is R4's only migration, and every other R4 task builds on its tables and names. CO-074 is D4 because it decides what runs: only an approved version may create or change a campaign, and a slip there hunts and drafts without the owner's say. CO-077 is D4 because it writes what a real person reads under the owner's name, and a trusted campaign sends it without review.

### Release R5: social publishing

**Workers for R5 are Antigravity agents, as in R4** (owner, 2026-11-30), with the same profiles and escalation. As in R4, the foundational and most complex tasks stay on Claude Opus: every D4 (the schema, the shared names, the guard, a key, the send path and the owner-key screen) on `claude-xhigh`, and CO-092 (the Publisher interface every later R5 task builds on) on `claude-high`. Micro-tasks CO-106 (the unresolved-send alert handles posts, found by CO-096) and CO-107 (a hand-off recorded after a mid-flight edit, found by CO-100) are on `claude-high` too, because they sit on the send path.

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (7) | CO-108 The publisher on its own host name (from CO-104's review) · CO-090 Social publishing schema · CO-091 Publishing names · CO-096 The guard publishes posts · CO-098 Postiz key and networks on Connections · CO-100 Posts go out through the guard · CO-104 Fleet Publishing screen and the publisher's port |
| **D3 → `claude-high`** (1) | CO-092 Publisher interface, Postiz channel and fake |
| **D3 → `agy-neon-high`** (7) | CO-095 Posts store, rules and decisions · CO-097 Postiz in the Compose stack · CO-099 The weekly batch · CO-101 Outcomes and stopped networks · CO-102 Fleet turns publishing on and sets up networks · CO-103 Posts on screen · CO-109 R5 end to end |
| **D2 → `agy-carbon-high`** (3) | CO-093 Designs · CO-094 Social publishing runbook · CO-105 Posts on the fleet screen |

- **CO-090 is D4** because it rebuilds `send_ledger`, the table that "never twice" (invariant 2) rests on, and a lost or mangled row would let a message go out again.
- **CO-091 is D4** because its post-cap default decides how many posts reach a public network each day, and its shared names (settings, config, action types, summary fields) are frozen once every later task builds on them.
- **CO-096 is D4** because it is the safety guard: every post must take invariant 1's path, and a bug there publishes twice or past a pause.
- **CO-098 is D4** because it handles a key (the bot's Postiz key), which must never appear in a page, log, action, error or URL.
- **CO-100 is D4** because it is the only code that hands a post to a public network, and a post once published cannot be recalled.
- **CO-104 is D4** because it puts a third-party program behind the owner's browser credential, and a mistake there gives Postiz, or anything on the machine, the key that opens every screen.

### Release R6: browser channels

**Workers for R6 are Antigravity agents, as in R4 and R5** (owner, 2026-12-01), with the same profiles and escalation. The owner then asked for some D4s on Antigravity too (2026-12-01). CO-115 (browser networks, Compose wiring checked by its tests), CO-119 (the bot's browser channel and its outcome mapping) and CO-123 (social drafts, never sent without the owner) are on `agy-neon-xhigh`. The D4s where a slip contacts or harms someone, or everything builds on them, stay on `claude-xhigh`: the two migrations (CO-111, CO-112), turn-taking (CO-114), the do-not-contact lists (CO-117), the guard (CO-118), LinkedIn's send clicks (CO-120), the environment runner (CO-121), sending on LinkedIn (CO-126) and the remote view behind the owner key (CO-128). CO-116 (the fleet drives a browser, which LinkedIn's pages and the fleet's runner build on) is on `claude-high`. The other D3s (CO-110 the browser image, CO-122, CO-125, and CO-129 end to end) are on `agy-neon-high`, and the D2s (CO-113, CO-124, CO-127) on `agy-carbon-high`.

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (11) | CO-144 A comment goes only on a post by the checked person (micro-task, from CO-121) · CO-143 The automation port needs its key (micro-task, from CO-115) · CO-111 Fleet schema for environments, accounts and shared caps · CO-112 Signals, message actions and the shared shapes · CO-114 Turn-taking: one lease per environment · CO-117 The shared lists take handles, and the fleet's check knows accounts · CO-118 The guard for browser channels · CO-120 LinkedIn's pages · CO-121 The fleet runs environments and serves the browser API · CO-126 A bot sends and reads on LinkedIn · CO-128 The remote view, behind the owner key |
| **D4 → `agy-neon-xhigh`** (3) | CO-115 Browser containers on their own networks · CO-119 A bot's browser channel · CO-123 Drafts for comments, connection requests and messages |
| **D3 → `claude-high`** (1) | CO-116 The fleet drives a browser |
| **D3 → `agy-neon-high`** (4) | CO-110 The browser environment image · CO-122 Finding people by their posts · CO-125 Environments on the fleet's screens · CO-129 R6 end to end |
| **D2 → `agy-carbon-high`** (3) | CO-113 Designs for environments, remote sign-in and social approvals · CO-124 The remote sign-in runbook · CO-127 Social work on a bot's screens |

Why each D4 is D4:

- **CO-111** is the only R6 fleet migration, and it rebuilds the shared do-not-contact and contact tables, which must keep every row (invariant 10).
- **CO-112** is the only R6 instance migration, and it adds the names every later R6 task builds on.
- **CO-114** is the turn-taking itself, the release's exit condition, and a concurrency mistake there lets two bots drive one account at once.
- **CO-115** decides which containers can reach a browser and its view, which is what keeps bots strangers (invariant 11).
- **CO-117** decides whether a person who opted out, or whom another bot holds, is contacted on LinkedIn, and enforces the shared caps.
- **CO-118** is the safety guard for a new channel, including the rule that contact follows a signal.
- **CO-119** decides whether a send counts as not sent or as an unknown outcome, the difference between a safe retry and a duplicate message to a person.
- **CO-120** clicks "send" to real people once the owner goes live, and must stop before sending on every challenge.
- **CO-121** runs every action under the lease and the shared caps, stops an account on a challenge, and filters each bot's inbox to its own people.
- **CO-123** decides that no social draft is sent without the owner, and handles untrusted post text that could try to steer the model.
- **CO-126** is the send path for a new channel (invariant 1) and handles stop requests that arrive there.
- **CO-128** puts the owner's sign-in stream behind the owner key, and a mistake there exposes a signed-in social account.

### Release R7: improvement tools

**Workers for R7 are Antigravity agents, as in R4 to R6** (owner, 2026-12-01), with the same profiles and escalation. As in R6, the tasks that everything builds on, or that change what a real person receives, stay on Claude Opus: both D4s on `claude-xhigh`, and on `claude-high` CO-132 (the counts, rates and verdicts every other R7 task reads) and CO-134 (the register whose saving rules every suggestion passes, which CO-137, CO-138 and CO-140 to CO-142 build on). The other D3s are on `agy-neon-high`, and the D2s on `agy-carbon-high`.

| Difficulty → profile | Tasks |
|---|---|
| **D4 → `claude-xhigh`** (2) | CO-130 Improvement tables and action types · CO-137 Applying a suggestion |
| **D3 → `claude-high`** (2) | CO-132 Counts, rates and how sure they are · CO-134 Suggestion register |
| **D3 → `agy-neon-high`** (4) | CO-133 Experiments · CO-138 Weekly review · CO-141 Model-written suggestions · CO-149 R7 end to end |
| **D2 → `agy-carbon-high`** (6) | CO-131 Designs · CO-135 Campaigns compared · CO-136 Quality screen · CO-139 Experiments screen · CO-140 Suggestions waiting · CO-142 Suggestions screen |

**Follow-ups after R7** (owner, 2026-12-01: "work on the follow up tasks as well"):
- **CO-146** (#395, one social validator) is on `agy-carbon-high`.
- **CO-147** (#351, the flaky pool e2e) is on `agy-neon-high`.
- **CO-148** (#213, the server-wide pause) is on `claude-xhigh`. It is D4 because it changes when a guardrail pauses every mailbox on the owner's server.

CO-130 is D4 because it is R7's only migration, and a merged migration can never be edited. CO-137 is D4 because it is the only R7 code that changes what new leads receive, and it must act only on the owner's click, never twice, never on a stale change and never on a guardrail.

CO-033 and CO-034 are D4 because they decide whether someone who opted out, or who another bot is already talking to, gets contacted. CO-040 is D4 because it handles keys and passwords. CO-043 and CO-044 are D4 because they are what keeps one bot from reaching another (invariant 11).

## R8: Copilot for small tasks, Claude for the rest (owner, 2026-12-10)

The owner asked for D1 and D2 tasks to run on GitHub Copilot and everything else on Claude.

| Profile | Agent | Model | Tasks |
|---|---|---|---|
| `copilot-auto` | `copilot` (Copilot CLI) | `auto` (Copilot picks the model; the owner's plan offered only `auto` on 2026-12-10) | CO-172, CO-173, CO-174, CO-176, CO-178, CO-161, CO-162, CO-164, CO-165, CO-167, CO-170 |
| `claude-high` | `claude` | Opus 5.5 @ high | CO-152, CO-153, CO-156, CO-157, CO-158, CO-160, CO-163, CO-166, CO-168, CO-169, CO-171, CO-175, CO-177, CO-179, CO-180, CO-181 |
| `claude-xhigh` | `claude` | Opus 5.5 @ xhigh | CO-151, CO-154, CO-155, CO-159 |

- Copilot bills each prompt against the owner's Copilot allowance (AI credits). When the owner turns on a named premium model in their Copilot settings, change the model in `profiles.json` only.
- At most 3 Copilot workers at once (`concurrency.copilot`). A Copilot task that fails twice escalates to `claude-high`.
- CO-151, CO-154, CO-155 and CO-159 are D4: the sign-in gate, the cut-over that keeps agents apart (R8-1, R8-2), and secrets.

## R9: Claude only (owner, 2026-12-11)

Copilot's quota is used up, so R9 does not use `copilot-auto`. D4 tasks run on `claude-xhigh` and every other task on `claude-high`.

| Profile | Agent | Model | Tasks |
|---|---|---|---|
| `claude-high` | `claude` | Opus 5.5 @ high | CO-182, CO-187, CO-189, CO-191, CO-193, CO-194, CO-195 |
| `claude-xhigh` | `claude` | Opus 5.5 @ xhigh | CO-183, CO-184, CO-185, CO-186, CO-188, CO-190, CO-192, CO-196, CO-197, CO-198, CO-199 |

Why each D4 task is D4:
- **CO-183 and CO-197** hold R9's two migrations, and each decides who may get a first email.
- **CO-184** decides whether a stop request is honoured.
- **CO-185** changes what the queue does with a job that was running when the service died, send jobs included.
- **CO-186 and CO-190** change when a message is retried, held or counted, and when a mailbox pauses.
- **CO-188 and CO-192** change the safety guard and add the one new thing that sends.
- **CO-196** is the gate on sending without the owner's review.
- **CO-198** is the only route by which a lead the agent was unsure of becomes draftable.
- **CO-199** queries search engines for the owner, inside limits that must not be loosened.

## R10: Claude only, all on claude-high (owner, 2026-12-15)

Copilot's quota is still used up, so R10 does not use `copilot-auto`. No R10 task is D4, so every task runs on `claude-high`.

| Profile | Agent | Model | Tasks |
|---|---|---|---|
| `claude-high` | `claude` | Opus 5.5 @ high | CO-203, CO-204, CO-205, CO-206, CO-207, CO-208, CO-209, CO-210, CO-211, CO-212 |

The three D3 tasks that change what leaves or what is kept for good: CO-204 writes permanent entries to the shared do-not-contact list, CO-205 changes the headers and subject of a follow-up, and CO-206 adds the email channel's one write to a mailbox. A task that fails the gate twice escalates to `claude-xhigh` by the ladder below.

## R11: Claude only, all on claude-high (owner, 2026-12-25)

Copilot's quota is still used up, so R11 does not use `copilot-auto`. R11 changes only the web app's look; no task is D4, so every task runs on `claude-high`.

| Profile | Agent | Model | Tasks |
|---|---|---|---|
| `claude-high` | `claude` | Opus 5.5 @ high | CO-213, CO-214, CO-215, CO-216, CO-217, CO-218, CO-219, CO-220, CO-221 |

The three D3 tasks carry the most weight: CO-213 builds the shell and components every screen uses, CO-220 puts the drafted answer and its approval in a new place, and CO-215 splits the campaign form across tabs without losing a field. A task that fails the gate twice escalates to `claude-xhigh` by the ladder below.

## Merge policy

Every task PR, whatever its difficulty, goes through the same gate, and the PM merges it.

| Gate requires | Who merges |
|---|---|
| CI green (`ci.yml` running `make verify`); every changed path within the task's `owns` plus the shared registries; the PR mergeable and closing its task issue | PM, through `dispatch.mjs --gate --merge` |

Rules:
- **A failing gate goes to a fix agent:** the retained implementer, or a new agent with a self-contained spec on the same branch. The PM never fixes code itself.
- **PM docs PRs** (`--docs-gate`): decision records, task-file fixes and PM tooling merge on CI, the docs-path check and mergeability. No review.
- **Human checkpoint (optional):** set `"humanApproval": true` for a difficulty in `profiles.json`. The gate then returns `NEEDS_HUMAN` for those PRs and the PM waits for the owner.

Implementers self-check against [coding-standards §9](../engineering/coding-standards.md#9-self-check-before-opening-a-pr) before opening the PR.

## Escalation ladder

When a worker reports `--outcome failed`, or a PR fails the gate **twice** after fix rounds, the PM re-dispatches one step up:

```
claude-sonnet → claude-high → claude-xhigh → claude-max
```

The PM records the escalation and the reason as a comment on the GitHub issue. It never escalates on a timeout or an empty wait; those are checkpoints, not failures.

## Concurrency caps

At most 5 Claude agents at once (the cap from CEC Feedback, where 6 overloaded the PM machine). The dispatcher counts implementers against `concurrency.claude`; the PM keeps fix agents inside the same budget. Never run two migration-touching tasks at once ([tasks README rule 3](../tasks/README.md#conflict-avoidance-rules-for-parallel-agents)).
