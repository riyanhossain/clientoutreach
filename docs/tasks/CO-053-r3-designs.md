---
id: CO-053
title: Designs for mailboxes, preflight, trust and spot checks
milestone: R3
wave: 18
priority: P1
size: M
area: design
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-048]
owns: [design/build.mjs, design/out/connections.html, design/out/approvals.html, design/out/campaign.html, design/out/approvals-spot-check.html, design/out/campaign-trusted.html, design/README.md, design/styles.css]
---

## Context
R3 adds screens the approved design doesn't have yet: the mailbox table, adding a mailbox in three ways, the preflight per domain, the trust level of a campaign, and spot checks. Screens are built from the files in design/out, so they come first. Names and rules: architecture-fleet §13.

## Change
1. **`connections.html`**: the bot's mailboxes, each with its way, state, today's sends against its cap, ramp day and health. Also the add form with the three ways and their limits in PRD-v2 §9.4's words, the mail-server panel (host, IPv4), a preflight panel per domain (each record's state, "Check again", "Send a test", "It arrived"), and Resume on a paused mailbox.
2. **`approvals.html`**: a spot check shown as already sent, with Edit and Reject, and a line saying what each does to trust.
3. **`campaign.html`**: the trust level, the run of unedited approvals ("14 of 20"), and "Back to review all".
4. Keep the existing tokens and components, in light and dark.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- Design only: no Go code.
- Plain words for someone who isn't an engineer; no container names or file paths on screen.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The three files render in light and dark; screenshots in the PR
- [ ] Every state named in architecture-fleet §13 has a place on screen
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
