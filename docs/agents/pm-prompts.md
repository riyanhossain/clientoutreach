# PM Prompts — copy-paste prompts for driving the PM

These are prompts for the owner to start, resume and steer the Claude PM. The PM's operating rules live in [pm-playbook.md](./pm-playbook.md) and the `/outreach-pm` skill. These prompts only tell it *what* to do next.

## 1. Start the PM

From a regular terminal, with the Orca app running (`orca open`):

```bash
cd ~/orca/projects/clientoutreach
git pull --ff-only
caffeinate -dims &          # optional: keeps the Mac awake while agents work
node scripts/orca/dispatch.mjs --start-pm R0
```

That launches Claude (Opus 5.5 at `xhigh`) in an Orca terminal with `/outreach-pm R0` already filled in. The PM must run inside Orca, because that's what gives it a coordinator inbox.

If you start the Claude tab in Orca yourself, or want to give the PM more context, use this as the first message:

```text
/outreach-pm R0

You are the Client Outreach Bot PM. Run release R0 (Foundation) end to end, following docs/agents/pm-playbook.md and docs/agents/routing.md.

- Start with `orca skills get orchestration`. Create a new Run named "Client Outreach R0 — Foundation".
- Sync the issues, run `node scripts/orca/dispatch.mjs --ready --milestone R0`, launch ONE task first and confirm the round trip works, then dispatch every ready task within the concurrency caps using `--exec`.
- For each PR (no review agents):
  - run the gate (`--gate --pr N`) once its checks finish;
  - if it says MERGE_OK, merge with `--merge`, release the implementer, then run `--cleanup --exec`;
  - if it says BLOCKED, send the fix to the implementer or a fix agent.
- Dispatch newly ready tasks after every merge. Escalate tasks up the model ladder after a failure or two failed fix rounds.
- Decide everything the PRD and architecture.md allow. Ask me only before contacting a real person or a live account, adding a paid service or provider, or reversing one of my recorded decisions.
- Keep going until every R0 task is merged or blocked, then give me the end-of-session report.
```

## 2. Resume after a restart or a cleared window

```text
/outreach-pm R0

Resume, don't restart:
- find the existing "Client Outreach R0 — Foundation" Run with `orca orchestration run-list --json` and `run-use` it;
- check `worker-list --json` and the GitHub status:* labels;
- process every pending inbox message;
- continue the loop from where it stopped.
```

## 3. Move to the next release

```text
/outreach-pm R1

R0 should be complete. Check the R0 exit in playbook §6 and close the R0 epic and milestone.
Create the Run "Client Outreach R1 — Email outreach" and start dispatching R1 tasks.
```

| Release | Run name |
|---|---|
| R0 | `Client Outreach R0 — Foundation` |
| R1 | `Client Outreach R1 — Email outreach` |
| R2 | `Client Outreach R2 — The fleet` (version 2: read docs/PRD-v2.md and docs/architecture-fleet.md first) |

R2 has task files (CO-031 to CO-039). Releases R3 to R7 have none yet; each is planned before it starts.

## 4. Status check only

```text
/outreach-pm

Status only. Don't dispatch or merge anything. Report:
- merged, with PR links;
- in review;
- blocked, and on whom;
- workers currently running, with their agent and model;
- what's ready next.
```

## 5. Answering a blocked decision

```text
Decision on <CO-xxx / question>: <your answer>.
Record it in a docs PR (architecture.md or the task file), reply to the worker, and continue.
```

## Notes

- **Orca must stay running**, and the Mac awake, while the PM works.
- **No local state is needed.** The task files, the `/outreach-pm` skill, the scripts and the GitHub issues carry everything, so you can clear a PM window at any time and resume with prompt 2.
- **At the start only CO-001 (scaffold and CI) is ready.** CO-002 follows it, and the work fans out from there.
- **Going live is yours.** When R1 is built, follow `docs/runbooks/go-live-email.md` yourself; the PM never sends real email.
