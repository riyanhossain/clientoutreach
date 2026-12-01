---
id: CO-113
title: Designs for environments, remote sign-in and social approvals
milestone: R6
wave: 36
priority: P1
size: M
area: design
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-109]
owns: [design/build.mjs, design/styles.css, design/README.md, design/out/environments.html, design/out/environment.html, design/out/environment-view.html, design/out/fleet.html, design/out/fleet-bot.html, design/out/approvals-social.html, design/out/channels.html, design/out/lead.html]
---

## Context
R6 adds screens the approved design doesn't have yet: environments and their accounts on the fleet, the remote view the owner signs in through, the browser a bot uses, social drafts waiting for approval, and LinkedIn on a bot's Channels screen. Screens are built from the files in `design/out`, so they come first (PRD-v2 §13.3). **Platform terms:** LinkedIn's terms, like every network's, forbid automated use, and an account used this way may be restricted or banned. The owner accepts that per account on the environment screen (R6-10), so the statement must be plain and accurate; the owner decides whether to use it at all. Names and rules: architecture-fleet §16.3, §16.6, §16.7 and §16.9.

## Change
1. **`environments.html`** (fleet): every environment with its name, whether it is running, its memory, the bots that use it, and each account's state in plain words ("Signed out", "Reading only", "Live", "Stopped: asked to sign in again"). Who is using it now ("Bot 2's turn", "Free", "You're in the view"). "New environment".
2. **`environment.html`** (fleet): one environment.
   - Add a network, with the terms statement and an "I accept this risk" box.
   - Per account: "Sign in" (opens the view), "I've signed in", "Go live" (from reading only), and today's comments, requests and messages against the account's caps, with the ramp.
   - A stopped account says what happened and the two steps back.
   - Archive, disabled while a bot uses the environment.
3. **`environment-view.html`** (fleet): the browser's screen inside the frame, the account it's for, "Done", and one line saying the bots wait while it's open and the password goes only to the site.
4. **`fleet-bot.html`**: "Browser": its own, Bot N's, or none. Resources rows for the bot's container and its environment, a shared one marked shared.
5. **`fleet.html`**: environment rows in the Containers card, comments in Today's work, and a stopped account in Needs you.
6. **`approvals-social.html`** (bot): a comment, a connection request with its note, and a message, each showing the signal that allows it (the post's quotation and link, the reply, the accepted request), with Approve, Edit, Reject and Snooze, and no trust wording.
7. **`channels.html`** (bot): a LinkedIn panel with the account's state, "Turn on" only while it is live, today's actions against the caps, and "Shared with another bot" when it is.
8. **`lead.html`**: a person found on LinkedIn, with their signals.
9. Add the new files to `design/README.md`'s table.

## Interfaces
- **Consumes:** architecture-fleet §16's states, stop reasons, signal kinds and routes; the existing tokens and components.
- **Produces:** the design files above, which CO-125, CO-127 and CO-128 build to.

## Constraints
- Design only: no Go code.
- Plain words for someone who isn't an engineer: no container names, ports, handles in code form or file paths on screen.
- Check LinkedIn's current User Agreement before writing the terms statement, and cite it with the date in the PR.
- Keep the existing tokens and components, in light and dark.
- Never contact a real person or a live account; tests use in-process fakes. Sample names come from example data only.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Every file renders in light and dark; screenshots in the PR.
- [ ] Every account state, stop reason and signal kind in §16 has a place on screen.
- [ ] The terms statement cites LinkedIn's current terms, with the date read, in the PR.
- [ ] `make verify` is green.

## References
PRD-v2 §11, §13 and §17 · architecture-fleet §16 · design/README.md
