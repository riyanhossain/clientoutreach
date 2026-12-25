---
id: CO-213
title: The new look's foundation: tokens, the shell and the shared components
milestone: R11
wave: 64
priority: P1
size: L
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-212]
owns: [web/src/styles/tokens.css, web/src/index.css, web/src/components/**, web/src/nav.ts, web/src/nav.test.ts, docs/engineering/coding-standards.md, design/README.md]
---

## Context
The owner asked for a new look, taking inspiration from another outreach product's dashboard (architecture-r11 §1). The approved mockups are in `design/web-r11/` (open `index.html`); `design/web-r11/tokens.css` is the new token file. Every screen draws its colours, radii and type from `web/src/styles/tokens.css` and its frame from `web/src/components/`, so this task gives every screen the new look at once. The screen tasks of wave 65 then rework each screen's layout.

What exists:
- `AppShell.tsx` puts the sidebar and top bar on a tinted frame and the page on a white sheet; below 861 px the sidebar opens full screen.
- `Sidebar.tsx` has the mark, the agent switcher at the top and a flat list of `nav` entries. `TopBar.tsx` has the menu button, the leads search and the account menu.
- `Kpis.tsx` is one container split by rules, with no icons. `Panel`, `Pill`, `Meter`, `Empty`, `Field`, `SequenceStrip`, `Mark` and `ui/button.tsx` follow R8's rules.
- `routes/channels/parts.tsx` has a key-value `Rows`; several screens draw their own tabs.

## Target
The R11 tokens, shell and shared components (architecture-r11 §4, §5, §6), with every existing screen still working and taking the new look.

## Change
1. **Tokens.** Copy `design/web-r11/tokens.css` over `web/src/styles/tokens.css` as it is. `index.css` keeps its base rules.
2. **AppShell.** The ground holds one white sheet, `--sheet-inset` from every edge from the frame width up, with a thin border and `rounded-sheet`. The sheet holds the sidebar, then the top bar over the page. A collapsed state shows the sidebar at `--sidebar-collapsed-width`, icons only, until the page is reloaded. Below 861 px the sheet fills the screen and the sidebar is a drawer from the left over `bg-scrim`; the scrim, Escape and a change of page close it.
3. **Sidebar.** The mark and "Outreach" at the top. The leads search under it in one agent's scope, moved from the top bar with the same behaviour. The entries under their group labels (architecture-r11 §5). The current entry has the `active` fill and an orange icon. The agent switcher moves to the bottom as a card (initials, name, ID or agent count) whose menu opens upward. Collapsed, each entry keeps its name as its accessible name.
4. **Badges.** Orange, only above zero: Approvals from the approvals route's `counts.all` (query key `["approvals", agent, "all"]`), Inbox from the unread alerts (`["alerts", agent]`), Needs you from the needs list (`["needs"]`). Use the screens' own keys and routes, so nothing is fetched twice.
5. **TopBar.** The menu button on a phone; the sidebar toggle, back and forward (browser history) and the breadcrumb from the frame width up; the account menu on the right. `crumbsOf(path, agentName)` gives the scope (the agent's name, linked, or "All agents"), then the nav entry the path starts with, as a link when the path goes deeper. A path that starts with no entry has the scope alone.
6. **nav.ts.** `NavEntry` gains an optional `group`, set on the existing entries as architecture-r11 §5 says, in the order they have. `navGroups(entries)` (in `Sidebar.tsx`) splits them where the group changes.
7. **New shared components,** each used by two screens or more: `PageHeader` (title, pills, one-line explanation, actions), `Tabs` (a tablist with an orange underline and a count pill per tab; buttons, or links when an item has a `to`), and `Rows` (key-value rows split by light rules, an optional icon per key, and `stacked` for narrow panes), built from `routes/channels/parts.tsx`'s `Rows`, which CO-216 removes.
8. **Changed shared components.** `Kpis`: separate cards, four across from the frame width, two then one on a phone; each `Kpi` gains optional `icon`, `tone` (`"positive"` colours the figure green) and `meter` (`{ value, max }`, drawn with `Meter`), and existing callers keep working. `Panel`: optional `icon` beside the title. `Pill`: 6px radius and an `accent` tone. `ui/button.tsx`: `primary` is the orange fill. `Meter`, `Empty`, `Field`, `SequenceStrip` (reply mark orange) and `Mark` take the new tokens.
9. **The rules.** Change coding-standards.md §10 as architecture-r11 §9 says, as owner decision 2026-12-25, and point `design/README.md` at `design/web-r11/`.

## Interfaces
- **Produces:** `PageHeader`, `Tabs`, `Rows`; `Kpi.icon`, `Kpi.tone`, `Kpi.meter`; `Panel`'s `icon`; `Pill`'s `accent` tone; `NavEntry.group`; `crumbsOf`, `navGroups`.
- **Consumes:** the approvals, alerts and needs routes, as their screens already call them.
- CO-214 to CO-221 build every screen on these.

## Constraints
- No API change: nothing under `internal/` changes.
- `nav.ts` is a shared registry. This task adds `group` to the existing entries, the one edit that is not an append, and is alone in its wave; it reorders and removes nothing.
- Keep each prop a component has today, so every screen still compiles and works before its own R11 task.
- The agent ID comes from `agentOf(location.pathname)` (coding-standards §10). The sidebar search builds the leads path from it as today.
- No new dependency. No hex colour or pixel size in a component the design does not name.
- Nothing of the reference product's own (name, logo, copy, colour) in code or in the screenshots' data.
- Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark) and 390 px of the agent overview, the drawer open, and the collapsed sidebar.
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `nav.test.ts`: "the agent's entries fall under Outreach, Setup, Improve and Agent in nav's order" and "the install's entries fall under Install after Overview and Needs you".
- [ ] `Sidebar.test.tsx`: "navGroups keeps nav's order and starts a group where the label changes"; "a badge shows only when its count is above zero".
- [ ] `TopBar.test.tsx`: "an agent's screen is crumbed as the agent's name, then its section"; "a deeper page links its section"; "a path with no nav entry is crumbed by its scope alone".
- [ ] `Kpis.test.tsx`: "a figure with a limit draws a meter at the true ratio, at most full"; "a figure without icon, tone or meter shows its label, value and note".
- [ ] `AppShell.test.tsx`: "the drawer closes when the page changes and on Escape".
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/overview-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §2, §4, §5, §6, §8, §9 · design/web-r11/ · coding-standards §10 · architecture-web §10
