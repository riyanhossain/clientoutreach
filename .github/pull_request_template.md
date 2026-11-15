## [CO-0xx] Title

Closes #

### What changed
<!-- 2–5 bullets. Link architecture.md sections if behaviour or interfaces changed. -->

### Acceptance (from the task file) — with evidence
<!-- Copy the task's Acceptance checklist; tick each item and add evidence: test names, command output, screenshots. -->
- [ ]

### Definition of done
- [ ] `make verify` is green
- [ ] Edited only paths in the task's `owns` and the shared registry files (or the coordinator approved an exception, noted below)
- [ ] Names match `docs/architecture.md`; no schema or exported-interface change outside the task
- [ ] No safety invariant weakened (architecture §9); nothing sends outside `safety.Guard`
- [ ] No secrets, no real personal data, no live sends
- [ ] External documentation checked (list what and when)

### Decisions / coordinator answers
<!-- Questions asked via Orca `ask` and the answers, or "none". -->
