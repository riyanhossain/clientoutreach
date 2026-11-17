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

CO-033 and CO-034 are D4 because they decide whether someone who opted out, or who another bot is already talking to, gets contacted. CO-040 is D4 because it handles keys and passwords. CO-043 and CO-044 are D4 because they are what keeps one bot from reaching another (invariant 11).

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
