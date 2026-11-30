---
id: CO-072
title: Designs for brief, strategy and evidence
milestone: R4
wave: 24
priority: P1
size: M
area: design
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-064]
owns: [design/build.mjs, design/styles.css, design/README.md, design/out/brief.html, design/out/strategy.html, design/out/strategy-edit.html, design/out/lead.html, design/out/fleet.html, design/out/fleet-welcome.html]
---

## Context
R4 adds screens the approved design doesn't have yet: the brief, the strategy with its versions, the owner's edit and dictation, and the evidence behind each lead. PRD-v2 §13.3 asks for new screens to be designed before they are built, and CO-080 and CO-081 build from these files. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`design/out/brief.html`, `design/out/strategy.html` and `design/out/strategy-edit.html` (new); `design/out/lead.html`, `design/out/fleet.html` and `design/out/fleet-welcome.html`; `design/build.mjs`, `design/styles.css` and `design/README.md`.

## Change
1. **`brief.html`** (`GET /brief`): the brief in the owner's words with Save; the starting point's hint, read only; a link to the identity (Settings, Profile).
2. **`strategy.html`** (`GET /strategy`):
   - The proposed version beside the approved one, section by section: who to reach; where (places and map categories, search phrases, pages to read); what makes a fit and which kind of evidence; the angles; the steps and days; daily volume; when to stop; how success is judged.
   - "What the bot didn't have": the missing facts.
   - Approve, Discard and Edit; "Propose a strategy"; and the box to write or paste a strategy in plain words.
   - Every state: no strategy yet, no brief yet, being written, proposed, approved, failed (with its plain reason, such as no model chosen for planning), and the history of superseded and discarded versions.
   - The line that nothing runs until the owner approves, and how a bot without web search says so.
3. **`strategy-edit.html`** (`GET /strategy/{id}`, editing): every field of a section, with each validation problem beside its field.
4. **`lead.html`:** the evidence, each quote with what it bears on (what they do, who they serve, a visible need) and a link to its page. The site-check card stays for leads checked that way.
5. **`fleet.html`:** "Planning" for a bot without an approved strategy, and "Strategy to approve" in Needs you.
6. **`fleet-welcome.html`:** the model step shows that the writing model also plans, and the last step lands on the bot's Strategy screen.
7. **`README.md`:** rows for the new files and the tasks that build them (CO-080, CO-081).

## Interfaces
- **Consumes:** the routes, statuses and states in architecture-fleet §14.
- **Produces:** the design files CO-080 and CO-081 build from.

## Constraints
- Design only: no Go code.
- Keep the existing tokens and components, in light and dark ("Achromatic ledger", `design/README.md`).
- Plain words for someone who isn't an engineer; no container names, job kinds or file paths on screen.
- Sample data is invented: `.example` addresses and made-up businesses only.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The six files render in light and dark; screenshots in the PR.
- [ ] Every state named in architecture-fleet §14 has a place on screen: each version status, missing facts, a dictated version, evidence with page links, "Planning" and "Strategy to approve".
- [ ] `make verify` is green.

## References
PRD-v2 §6.2, §7, §8, §12.2 and §13 · architecture-fleet §14 · `design/README.md`
