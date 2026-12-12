---
id: CO-201
title: The Connections screen states the pause thresholds the code uses (micro-task)
milestone: R9
wave: 59
priority: P1
size: S
area: web
difficulty: D1
profile: claude-high
reviewers: []
depends_on: [CO-186]
owns: [web/src/routes/connections/Mailboxes.tsx]
---

## Context
CO-186 (#564) lowered a mailbox's automatic pause to at least 3 bounces (and over 5% of sends) and at least 3 stop requests (and over 3%). `web/src/routes/connections/Mailboxes.tsx:36-37` still tells the owner "at least 5". CO-194 found it while walking the screens.

## Change
1. Change the two "at least 5" figures in that text to "at least 3", matching `internal/pool/health.go`. Keep the rest of the sentence.
2. Read the thresholds in `internal/pool/health.go` first, and write the numbers the code actually uses.

Nothing else changes.

## Acceptance
- [ ] The text matches `internal/pool/health.go`. Paste both in the PR.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
CO-186 #564 · CO-194 #582
