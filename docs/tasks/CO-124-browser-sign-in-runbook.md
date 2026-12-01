---
id: CO-124
title: The remote sign-in runbook
milestone: R6
wave: 38
priority: P1
size: M
area: docs
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-110, CO-113, CO-115]
owns: [docs/runbooks/browser-sign-in.md]
---

## Context
Signing in to a social network is the owner's step, by hand, through the remote view. No bot, agent or worker ever holds or types a social password (R6-8). The owner is not an engineer and never edits a file. **Platform terms (an owner decision):** LinkedIn's terms, like every network's, forbid automated use, and an account used this way may be restricted or banned. The runbook says so plainly before any step, and the owner decides. Names and rules: architecture-fleet §16.2, §16.3, §16.6 and §16.11.

## Change
1. Write `docs/runbooks/browser-sign-in.md` for someone who isn't an engineer:
   1. **What an environment is,** what it costs in memory (from CO-110's README), and the decision about the network's terms, in plain words, with a link to LinkedIn's current User Agreement and the date it was read.
   2. **Creating an environment** on the fleet's screen, and choosing which bots use it: their own, or shared, which means the bots take turns and share one set of caps.
   3. **Adding LinkedIn,** accepting the terms statement, opening the view and signing in by hand, including two-step verification, then "I've signed in".
   4. **Reading only:** what to check for a few days (the people and posts each bot finds) before pressing "Go live".
   5. **Live:** the account's caps and the 14-day ramp, and that every comment, request and message waits for approval.
   6. **When it stops** (sign in again, a verification, a warning, a page that changed): what each means, why the product never works around one, and the steps back.
   7. **What the product never does:** solve captchas, use proxies, create accounts, or hide that it is automated.
2. Match the screen labels to `design/out/environment.html` and `environment-view.html` (CO-113). Where the design and the runbook differ, say so in the PR; the screen task follows the runbook.

## Interfaces
- **Consumes:** CO-110's memory figures and image facts; CO-113's screen labels; CO-115's container names, which never appear on screen or in the runbook.
- **Produces:** `docs/runbooks/browser-sign-in.md`.

## Constraints
- Docs only.
- No real account, name, handle or password anywhere; examples use example data.
- A reader can follow it without a terminal command after the install line, and without editing a file.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The terms decision comes before every step, with a link and the date read.
- [ ] Every label matches the designs, or the PR lists each difference.
- [ ] A reader can follow it without editing a file or typing a command after the install line.
- [ ] `make verify` is green.

## References
PRD v1 §6.4 · PRD-v2 §11.2, §11.3 and §17 · architecture-fleet §16.2–§16.6 and §16.11
