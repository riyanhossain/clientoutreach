---
id: CO-060
title: A second model pass checks every fact
milestone: R3
wave: 20
priority: P0
size: M
area: drafting
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-054]
owns: [internal/drafting/**]
---

## Context
A trusted draft sends without waiting only if a second, separate model pass matches every factual statement to stored evidence or the bot's identity (PRD-v2 §10, check 3). It's a model's judgement, which is why spot checks stay. Names and rules: architecture-fleet §13.

## Change
1. **Only for drafts in a `trusted` campaign:** run a fact-check prompt on the model task `review`. It lists each factual statement and the evidence or identity line it matches.
2. **Setting `FactsMatched`:** true only when every statement is matched. Any unmatched statement, an answer that can't be parsed, or no `review` model configured leaves it false, so the draft waits.
3. Record `draft.checked` with the counts, never the draft text, at Info level.

## Interfaces
- **Consumes and produces:** the names in architecture-fleet §13.2 for this task's packages.

## Constraints
- The check's cost counts against the bot's model budget like any other call.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestRunsOnlyForTrusted`
- [ ] `TestAllMatchedSetsFactsMatched`
- [ ] `TestUnmatchedStatementWaits`
- [ ] `TestMalformedCheckWaits`
- [ ] `TestNoReviewModelWaits`
- [ ] `make verify` is green.

## References
PRD-v2 §9 and §10 · architecture-fleet §13
