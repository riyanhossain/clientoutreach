---
id: CO-219
title: Sign-in, setup and first run in the new look
milestone: R11
wave: 65
priority: P2
size: S
area: webapp
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/sign-in/**, web/src/routes/setup/**, web/src/routes/welcome/**, web/src/routes/new-agent/**, web/src/components/AuthCard.tsx]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. The screens before sign-in sit on the bare ground in `AuthCard`; first run walks the owner through setting up the first agent. The sign-in mockup is `design/web-r11/signin.html`.

What exists:
- `AuthCard.tsx` (the card, `FormError`, `Hint`), used by Sign in and Setup. `LeadActions.tsx` imports `FormError` from it.
- `Welcome.tsx` with its steps (`steps.ts`, `JobStep`, `ModelStep`, `MailboxStep`, `DoneStep`, `parts.tsx`), and `NewAgent.tsx`.

## Target
Sign in, Setup, first run and a new agent in the R11 look (architecture-r11 §7).

## Change
1. **AuthCard.** The white card on the warm ground, `rounded-sheet`, the wordmark at the top, the title and sentence, the fields at the large size, and the submit button as the one primary, full width. `FormError` and `Hint` keep their names and props.
2. **Sign in and Setup** use it unchanged in what they ask and say.
3. **First run.** The steps as numbered circles in the orange tint: the step shown is current, a step the server marks `done` has a check. Each step's `Card` takes `Panel`'s look; Back and the step's action stay in its foot, the action as the one primary.
4. **A new agent** takes `PageHeader` and `Panel`.

## Interfaces
- **Consumes:** the auth, setup, welcome and agents routes as they are.
- **Produces:** nothing new.

## Constraints
- No API change: nothing under `internal/` changes. The words of every error are the server's codes mapped as today.
- Secrets stay write-only: the model key and mailbox password fields send a value and show only whether one is kept.
- The agent ID, in `agents/{id}/welcome/{step}`, comes from `agentOf(location.pathname)`; a step comes only from `steps.ts`'s list.
- No new dependency. Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark) and 390 px of Sign in (with a wrong password), Setup, each first-run step and a new agent.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `steps.test.ts`: "a step the server marks done shows its check, and the step shown is current".
- [ ] The existing `steps.test.ts` tests pass.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/signin-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7 · design/web-r11/signin.html · CO-152, CO-168
