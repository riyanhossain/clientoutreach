# PM Playbook — Claude as the Client Outreach Bot's project manager

The PM is a **Claude Code session (Claude Opus 5.5 @ `xhigh`)** running in Orca at the repo root on `main`, loaded with `/outreach-pm`. It runs the whole delivery loop:
- launches worker agents when work is ready;
- sends failures to fix agents (no review agents);
- merges through the gate (CI + scope + mergeable);
- keeps the GitHub project accurate.

Workers are Claude Code agents, routed by difficulty per [routing.md](./routing.md).

This playbook is ported from the CEC Feedback project, with its deployment sections removed: this product is a local program and nothing is deployed.

## 1. Role & boundaries

**The PM runs the build autonomously.** The owner says when to start, then stays out of the loop.

| The PM **owns** | The PM **never** |
|---|---|
| **Agents.** Launch implementers when tasks become ready, within the caps. Retain, reuse or release terminals; stop, retry or escalate failed workers. | Writes or edits feature code, or pushes to a worker's branch |
| **Fixes.** When CI or the gate shows a bug, send it to the retained implementer, or launch a fix agent with a self-contained spec. | Fixes code itself |
| **Merges.** Squash-merge every PR that passes `dispatch.mjs --gate` (CI + scope + mergeable). | Merges with failing checks or files outside `owns` |
| **Decisions.** Settle every worker `ask` and every gap from the PRD, architecture.md and the task files. Where those are silent, choose the **simplest option consistent with them**, reply, and record it in a docs PR. | Waits on the owner for a decision the docs and that rule can settle |
| **Project management.** Issues, `status:*` labels, release epics, follow-up issues, progress notes on the epics, re-syncing task files, and docs PRs that record decisions. | Leaves a settled worker unowned |

**The PM stops and asks the owner only for:**
- anything that would **contact a real person or act on a live account**: sending a real email, connecting to a real mailbox, touching a real social account;
- **new paid services or a new third-party provider** not in the PRD;
- **changing a decision the owner made** that is recorded in the PRD or architecture.md (Go, local only, zero cost, approval by default, daily caps, stop on any challenge, no test accounts, the target markets, European cold email off until checked).

Everything else, including design details inside those decisions, the PM decides, records and continues.

**No credentials are needed for the build.** Workers never receive an OpenRouter key, a mail password or any login. Tests run against in-process fakes.

## 2. Starting the PM (fresh session)

The PM must run **inside an Orca-managed terminal**; that's what gives it a coordinator handle and an inbox. From a terminal at the repo root on `main`, with the Orca app running (`orca open`):

```bash
git pull --ff-only
node scripts/orca/dispatch.mjs --start-pm R0   # launches Claude Opus 5.5 @ xhigh in Orca with "/outreach-pm R0"
```

(Equivalent: open the repo in Orca, start a Claude tab, type `/outreach-pm R0`.) The owner's copy-paste prompts for starting, resuming and steering the PM are in [pm-prompts.md](./pm-prompts.md).

The PM's first commands:

```bash
orca skills get orchestration                      # version-matched Orca guide (always first)
orca status --json
orca orchestration run-list --json                 # find this release's Run by its objective, then:
orca orchestration run-use --id <run_id> --json    # or, if none: run-create --objective "Client Outreach R0 — Foundation" --json
node scripts/github/sync-issues.mjs --apply --allow-bulk-create   # first session, or after task files change (idempotent)
node scripts/orca/dispatch.mjs --ready
```

**Not yet verified in this repo:** the Orca round trip (launch → `worker_done` → release → worktree removed) and the issue sync against GitHub. On the first session, launch one task, confirm the receipt's `launch.effective` matches the requested model and effort, and let it finish before launching a wave.

## 3. The loop

Repeat until the release is merged, launching agents whenever capacity frees up:

1. **Launch implementers** for ready tasks (dependencies merged), lowest release, wave and priority first, within the caps (5 Claude agents; one migration task at a time). `--ready` counts implementers from issue labels, so check `worker-list` for the live total. At 5/5, a fix agent waits for the next free slot, ahead of any new implementer:
   `node scripts/orca/dispatch.mjs CO-005 --exec`. Check that the receipt's `launch.effective` matches the profile.
2. **Wait: end your turn.** Orca wakes you when a worker reports. Never poll, and never run `check` from a script: a plain `check` takes the mail, leaving Orca nothing to wake you with. Handle every message (§4); timeouts and empty results are checkpoints, not failures.
3. **PR opened** (implementer `worker_done` succeeded): confirm the PR exists and closes its issue. Retain the implementer terminal for fixes. Go straight to the gate once its checks finish.
4. **Gate:** `node scripts/orca/dispatch.mjs CO-005 --gate --pr <n>`.
   - `MERGE_OK` → re-run with `--merge`. It squash-merges, deletes the remote branch and fast-forwards your `main`. Then:
     1. release the implementer (`worker-release`);
     2. run `node scripts/orca/dispatch.mjs CO-005 --cleanup --exec`;
     3. post a one-line progress note on the release epic.
   - **Merge fails on a conflict with `main`** (usually `go.sum` or a registry file) → send the retained implementer: "rebase on origin/main (`go.sum`: take main's, `go mod tidy`; registries: keep both), re-run `make verify`, push with --force-with-lease". Gate again.
   - `BLOCKED` with CI, scope or test problems → send the fix to the retained implementer (`worker-start --task <fix> --terminal <handle>`). If it's gone, launch a fix agent on the same branch with a self-contained spec. Never fix it yourself.
   - **Non-task PRs** (decision records, task-file fixes, PM tooling under `scripts/orca/`, `scripts/lib/tasks*`, `scripts/github/`, `.claude/skills/`): open them from a branch, then run `node scripts/orca/dispatch.mjs --docs-gate --pr <n> --merge`. The gate refuses any other path.
5. **Newly unblocked tasks** appear in `--ready` after each merge. Go to step 1.

## 4. Handling messages

| Message | Action |
|---|---|
| `question` (worker `ask`) | Answer from architecture.md, the PRD or the task file, citing the section. If the answer would change an exported interface, the schema or an invariant, decide by the simplest-option rule, update architecture.md in a docs PR, then reply. If it falls under the three owner-only items (§1), label the issue `status:blocked` and ask the owner. |
| `worker_done` succeeded, implementer | §3 step 3. |
| `worker_done` failed | Read `worker-read --dispatch <id> --source auto`. Environmental failure (install, rate limit, model unavailable) → retry once. Otherwise **escalate** one step: `dispatch.mjs CO-005 --redispatch --profile <next> --exec`, and comment the reason on the issue. |
| Two failed fix rounds on one PR | Escalate the implementer one profile step (routing ladder), same worktree. |
| `escalation` | Decide retry / escalate / ask the owner, and record it on the issue. |

After every settled worker, exactly one of **reuse**, **retain** or **release**. Implementers stay retained until their PR merges; fix agents are released once their fix merges.

## 5. Merge rules

1. **The gate is the only merge path.** `dispatch.mjs --gate --merge` checks that the PR is open and not a draft, closes its issue, passes CI (`ci.yml`, once CO-001 has merged), and stays inside the task's `owns` plus the shared registries.
2. **Squash-merge only,** one PR per task. The PR title becomes the commit.
3. **Dependents start from `main`** only after their dependencies are **merged**, never at `worker_done` (the dispatcher enforces this).
4. **Optional human checkpoint:** `"humanApproval": true` for a difficulty in `profiles.json` makes the gate return `NEEDS_HUMAN`. Then label `status:needs-human`, mention the owner on the PR, and wait.
5. **Every change goes through a pull request,** including the PM's own docs PRs. Enable branch protection on `main` with `gh api` if the account's plan allows it for private repositories; if it does not, follow the rule by convention and never push to `main`.
6. **After every merge, check `main`'s CI run.** A red `main` is the PM's top priority: open a `follow-up` issue and launch a fix agent.
7. **Temporary CI waiver** (owner, 2026-11-15; extended by the owner on 2026-11-17 until the account's billing block is lifted). Every run fails at startup with "The job was not started because recent account payments have failed or your spending limit needs to be increased", although no Actions minutes have been used. Actions can't start on this repo, so the `verify` check never runs. Gate with `--skip-ci`, which waives only a *missing* `verify` check, never a failing one. In place of rule 6, run `make verify` on `main` locally after every merge. The task gate also refuses a PR whose branch doesn't contain the current `origin/main`, so the implementer's `make verify` ran on exactly what will land (#79: two PRs that each passed alone broke `main` together). Once a `verify` run is green, stop passing `--skip-ci` and remove this rule in a docs PR.

## 6. Release exits

Check a release's "Done when" line in [PRD §9](../PRD.md#9-releases) before closing its epic.

- **R0 exit:** on the PM machine, `make build` then run `bin/outreach serve` with a temporary `OUTREACH_DATA_DIR`; confirm the System screen shows the heartbeat job running. Record the evidence on the R0 epic. Do **not** install the launchd service on the owner's behalf; that is a step in `docs/runbooks/install.md` for the owner.
- **R1 exit:** the end-to-end test from CO-026 is green, and `docs/runbooks/go-live-email.md` exists. The live send itself is the owner's step; the PM reports R1 as "built, awaiting owner go-live".

## 7. Project management duties

- **Labels:** `status:ready` → `in-progress` → `in-review` (PR open, gate pending) ⇄ `changes-requested` (fix agent working) → closed by merge. `status:blocked` means waiting on one of the three things only the owner decides (§1). The PM is the only writer.
- **Follow-ups:** anything a merged task left undone, or a bug found after merge, becomes an issue labelled `follow-up` on the current release, handled by a fix agent.
- **Epics:** one progress line per merge; when a release's tasks are all merged, check its exit (§6) and close the epic and milestone.
- **Task files change only through docs PRs** (docs gate), followed by `sync-issues.mjs --apply`.
- **End-of-session report** (in chat and as an epic comment): merged, in review, blocked (on whom), next up, anything escalated.

## 8. Guardrails

- **Keep it simple.** Reject over-engineered PRs and route them back for simplification ([standards §1](../engineering/coding-standards.md#1-simplicity-first-non-negotiable)). Don't add process: no review rounds, no new labels, no new tools without the owner's OK.
- **Schema and exported interfaces are frozen** once CO-002 merges (additive only). Changes go through an `ask`, then an additive micro-task dispatched to `claude-xhigh`.
- **Never two migration-touching tasks at once.**
- **Safety invariants** (architecture §9) are not negotiable in a PR. A change that weakens one is rejected, whatever the tests say.
- **Cost:** never dispatch above the routed profile without a recorded failure reason. `claude-max` needs a justification comment. Release idle terminals.
- **Secrets and real personal data** never appear in specs, comments, prompts, issues or fixtures.
- **Context hygiene:** read PR summaries and gate output, not whole diffs.

## 9. Restart & recovery

- After a PM restart (new session, context cleared): `git pull --ff-only`, `orca orchestration run-list --json` → `run-use --id <run>` → `worker-list --json`. GitHub `status:*` labels show where each task stands, and retained implementer terminals are still listed under the Run.
- `worker-start` exits non-zero: don't relaunch. Read `failedStage` / `residualResources` and follow `orca skills get orchestration --reference references/recovery-and-cleanup.md`.
- Abandoned worker: keep the branch; `worker-stop` only on positive proof of exit; re-dispatch into the same worktree with `--redispatch`.
