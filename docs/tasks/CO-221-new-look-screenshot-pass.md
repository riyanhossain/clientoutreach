---
id: CO-221
title: Every screen in the new look: the screenshot pass
milestone: R11
wave: 67
priority: P1
size: M
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-214, CO-215, CO-216, CO-217, CO-218, CO-219, CO-220]
owns: [web/src/routes/**, web/src/components/**]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components, and CO-214 to CO-220 reworked the screens with mockups. The other screens (Posts, Brief, Strategy and its editor, Experiments, Quality, Suggestions, Costs, System, Settings, Profile, Countries, Agents, Browsers and a browser's view, Publishing, Resources, Account, Not found) took the new tokens but still draw their own R8 headers, figures and cards.

## Target
Every route in the R11 look, proved by screenshots, with no screen left looking like R8 (architecture-r11 §11, exit check).

## Change
1. **Shoot every route** at 1440 px light and dark and at 390 px: in the all-agents scope, in one agent's scope, before sign-in and in first run. Use a build with sample data: an agent with leads, replies, drafts, campaigns and a mailbox.
2. **Fix each screen that still looks like R8:** a hand-drawn header becomes `PageHeader`; a row of figures becomes `Kpis`; a bordered box becomes `Panel`; hand-drawn tabs become `Tabs`; a key-value list becomes `Rows`; a near-black primary, a teal mark, an old radius or a stray colour takes the tokens. Nothing a screen shows or does changes.
3. **Fix what the screenshots show** in the screens of CO-214 to CO-220 too, with the same limit.
4. **The PR** has every screenshot, grouped by scope, and a list of each route with what changed or "already right".

## Interfaces
- **Consumes:** every screen's routes, as they are.
- **Produces:** nothing new.

## Constraints
- No API change: nothing under `internal/` changes. No behaviour change: only classes and the shared components replace hand-drawn markup.
- This task is alone in its wave, so it may touch any screen and shared component; it adds no component that fewer than two screens use.
- The agent ID comes from `agentOf(location.pathname)`. Replace any remaining `useParams()` that feeds an API path with it, or with a whole-number check for other IDs (coding-standards §10).
- No new dependency. Every file stays under 400 lines.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Never contact a real person or a live account. `@example.com` addresses and example domains only in the sample data.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Screenshots of every route in `web/src/routes.tsx` at 1440 px light and dark and at 390 px, attached to the PR.
- [ ] The route list in the PR: each route, and what changed or "already right".
- [ ] No screen keeps a near-black primary button, a teal colour or R8's frame.
- [ ] Every existing Vitest test passes; any changed only where a label moved.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7, §8, §11 · design/web-r11/ · coding-standards §10
