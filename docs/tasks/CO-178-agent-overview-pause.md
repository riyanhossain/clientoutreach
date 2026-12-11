---
id: CO-178
title: One agent's Overview can pause and resume its sending (micro-task)
milestone: R8
wave: 52
priority: P1
size: S
area: web
difficulty: D1
profile: copilot-auto
reviewers: []
depends_on: [CO-156]
owns: [web/src/routes/agent-overview/**]
---

## Context
In the old app, every page of a bot had a **Pause sending** button in the sidebar (`POST /pause`). While the bot was paused, a banner with **Resume** (`POST /resume`) took its place. In the new app, pausing works from the Agents list and from the Overview ("Pause all sending"), but one agent's own Overview (`web/src/routes/agent-overview/AgentOverview.tsx`) has neither the button nor the paused banner. A UI parity review found this before the owner's hand check.

## Target
`web/src/routes/agent-overview/`.

## Change
1. The agent's Overview shows **Pause sending** while the agent is running. While it is paused, it shows a banner ("Paused: nothing new is drafted or sent; replies and opt-outs are still read") with **Resume**.
2. Both call the existing `POST /api/agents/{id}/pause` and `/resume` routes (CO-156). Afterwards they refresh the agent's queries.
3. The agent ID comes from `agentOf` (coding standards §10).

Nothing else changes. No new route.

## Constraints
- Touch only the paths in `owns`. One near-black primary button per screen, as the design rules require: Pause is a secondary button.

## Acceptance
- [ ] Vitest: the button shows Pause when the agent is running and Resume when it is paused, and calls the right route.
- [ ] Screenshots of the running and paused states at 1440 px (light and dark).
- [ ] `make verify` is green.

## References
CO-156 #482 · architecture-web §6.3 (pause keeps today's meaning)
