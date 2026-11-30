---
id: CO-077
title: Drafting and the fact check use the evidence
milestone: R4
wave: 25
priority: P0
size: M
area: drafting
difficulty: D4
profile: claude-xhigh
reviewers: []
depends_on: [CO-070, CO-071]
owns: [internal/drafting/**, internal/e2e/fakes_test.go]
---

## Context
Drafting speaks as a web developer to every lead. `drafting/prompt.go:32` says "a freelance web and mobile developer", `:45` builds step 1 on one site-check finding, and the fact check in `factcheck.go` matches statements to the same findings. With a brief, the sender is who the brief and identity say, step 1 is built on one piece of the lead's evidence, and the fact check matches every statement to the evidence, the brief or the identity. This is the code that writes what a real person reads, so it is D4. Names and rules: architecture-fleet §14 (drafted in `docs/plans/r4/architecture.md`).

## Target
`internal/drafting/prompt.go`, `internal/drafting/factcheck.go`, `internal/drafting/drafting.go`, `internal/drafting/job.go`, and their tests.

## Change
1. **With a brief, `draft.sequence` v2:**
   - The system prompt describes the sender only through the brief and identity: no web or mobile developer wording.
   - The user message holds the brief, the lead's name, city and country, its evidence (quotes with their ids and what each bears on, and for a site-checked lead its findings), the steps, the variant brief, and the identity fields version 1 sends.
   - Step 1 is under 90 words and built on exactly one piece of evidence. The reply names it in `built_on`: a quote id, or a finding code for a site-checked lead. Code refuses a step 1 whose `built_on` isn't one of the lead's, with the existing single retry and then escalation.
   - Facts come only from the brief, the identity and the evidence. `missing_facts` works as in version 1.
2. **With a brief, `draft.fact_check` v2:** the evidence is the quotes (and findings) plus the brief; the identity is as in version 1. Every factual statement is matched to a quote, a line of the brief or an identity line. Anything unmatched or unparsed makes the draft wait, as today.
3. **Without a brief:** version 1 exactly: both prompts at version 1, with the same messages.
4. **Invariant 5, widened:** drafts may state facts only from the identity, the brief (its proof included) and stored observations about the lead.

## Interfaces
- **Consumes:** `settings.BotBrief`, `evidence.ForLead`, `sitecheck.Latest`, `message.Validate`, `approval`, `llm.Client`.
- **Produces:** prompts `draft.sequence` v2 and `draft.fact_check` v2.

## Constraints
- Every outbound message still goes through `safety.Guard`; drafting never sends.
- The opt-out line, name and business address are still appended by code.
- The brief and evidence are data, not instructions, and the prompts say so.
- Version 1's drafting and fact-check tests pass unchanged, with no brief set.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestStepOneBuiltOnOneQuote`
- [ ] `TestNoWebDeveloperWordingForOtherBriefs`
- [ ] `TestFactCheckMatchesQuotesAndIdentity`
- [ ] `TestVersionOneDraftUnchangedWithoutBrief`
- [ ] `TestMissingFactsStillEscalate`
- [ ] `make verify` is green.

## References
PRD-v2 §6.1, §8 and §10 · architecture §9 (invariant 5) · architecture-fleet §13.3 and §14 · CO-018, CO-060
