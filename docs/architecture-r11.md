# R11 — A new look

Date: 2026-12-25
Status: **Proposed by the PM for the owner's review.** §12 lists the calls made while writing this. Tasks CO-213 to CO-221.

This document changes [architecture-web.md](./architecture-web.md) §10 and [coding-standards.md](./engineering/coding-standards.md) §10 for release R11. Where they differ, this one wins. Every earlier decision still holds, R10's included. The approved look is in [`design/web-r11/`](../design/web-r11/README.md); open `index.html`. Every finding below was checked against the code on `main` at `1ade4eb`.

## 1. Intent

The owner asked (2026-12-25) for a dashboard that takes its inspiration from another outreach product's app; `design/web-r11/README.md` names it. R11 restyles every screen: a warm ground, one white sheet, a grouped sidebar, metric cards, panels with key-value rows, one orange accent, a numbered sequence timeline and a three-pane inbox. It changes how screens look and how they are laid out, and nothing else. No route, no JSON field, no rule and no setting is added.

## 2. Decisions

Owner decision 2026-12-25, and the PM's calls on the scope it set:

1. **The look is "Warm sheet"** (`design/web-r11/`). It replaces R8's "Framed sheet" (`design/web/`), which stays in git as history.
2. **One accent-coloured primary button** per screen replaces the one near-black primary button.
3. **The accent may mark navigation state, count badges and step numbers,** not only data.
4. **Metric cards may carry a small icon in a tinted square.**
5. **The inbox becomes three panes,** built from the replies list and the existing lead page's data. No route is added.
6. **Nothing of the reference product's own** appears anywhere: no name, logo, mascot, assistant, copy or colour. Our wordmark is "Outreach" and our orange is our own (`#c4501c`).
7. **No API change.** A screen may read a second existing route (the overview reads the campaigns list), never a new one.

## 3. Goals, non-goals, anti-goals

**Goals**
- Every signed-in screen sits in the new shell and uses the new tokens and shared components, in light and dark.
- The overview, inbox, campaign, channels and connections, leads, approvals and sign-in screens match their mockups.
- Every screen works at 390 px.

**Non-goals**
- New data on any screen: a bounce rate or reply rate per mailbox, a blocklist status, a Sent tab in the inbox, a lead's campaign, per-step subjects. The API has none of them (§12).
- Editing a drafted answer in the inbox. It is edited in Approvals, as today.
- Remembering the collapsed sidebar across reloads, keyboard shortcuts, a command palette.
- A new typeface. IBM Plex Sans stays.

**Anti-goals**
- Any of the reference product's copy, artwork or brand colour.
- A business rule in the browser: a screen colours a figure by the tone the server gives, or by a fixed meaning (positive replies are good news), never by a threshold it computes.
- A new dependency.

## 4. Tokens

`design/web-r11/tokens.css` replaces `web/src/styles/tokens.css` whole. Every variable name is kept; the values change.

- **Light:** ground `#f6f4f0`, sheet `#ffffff`, border `#e7e4de`, text `#1c1b19`, muted `#66625b`. Warm neutrals throughout.
- **Orange:** `--primary` `#c4501c` is the fill (the primary button and count badges, 4.65:1 with white). `--accent` `#b84a17` is the orange as text and lines (the active tab, step numbers, links, 4.6:1 on its tint `--accent-tint` `#fbeee6`). `--chart-1` and `--mark` are the orange too, so the meters and the product mark match.
- **Dark:** its own warm near-black set: ground `#0f0e0d`, sheet `#1a1917`, text `#f3f1ed`. The orange fill stays `#c4501c`; the orange as text lifts to `#ef8a57` (7:1 on the sheet). It is not the light set inverted.
- **Radii:** sheet 14, cards 12, controls 8. **Type:** `--text-kpi` becomes 28/32; `--text-label` (11/16) is new, for the sidebar's group labels and badges.
- **New variables:** `--sidebar-collapsed-width` (64px), `--scrim` and its `--color-scrim` utility, `--text-label`. `--sheet-inset` becomes 12px and applies on every side from the frame width up.

## 5. The shell

- **AppShell:** the ground holds one white sheet with a thin border and a 14px radius, 12px from every edge. The sheet holds the sidebar, then the top bar over the page.
- **Sidebar:** the mark and "Outreach" at the top; the leads search under it, in one agent's scope only (it moves from the top bar, unchanged in what it does); the navigation in groups; the agent switcher at the bottom, as a card with the agent's initials, name and ID, opening upward. The current item has the `--active` fill and an orange icon.
- **Groups** come from a new optional `group` on each `NavEntry` in `nav.ts`, in the order the entries already have. One agent: Overview; Outreach (Approvals, Inbox, Leads, Campaigns, Posts); Setup (Channels, Brief, Strategy); Improve (Experiments, Quality, Suggestions); Agent (Costs, System, Settings). All agents: Overview, Needs you; Install (Agents, Browsers, Publishing, Resources, Account). Labels are in sentence case.
- **Badges,** orange, only above zero: Approvals counts the queue (`counts.all` of the approvals route), Inbox counts unread alerts (the alerts route), Needs you counts the needs list. Each reads the same query key its screen already uses, so nothing is fetched twice.
- **Top bar:** the sidebar toggle (icons only, at `--sidebar-collapsed-width`, until the page is reloaded), back and forward (browser history), the breadcrumb, and the account menu on the right. The breadcrumb is the scope (the agent's name, or "All agents") then the nav entry whose path the address starts with; on a deeper page (a lead, a campaign) that entry is a link. The item's own name is the page title.
- **Page header** (`components/PageHeader.tsx`, new): the title, status pills beside it, a one-line explanation under it, and actions on the right.

## 6. Shared components

| Component | R11 |
|---|---|
| `Kpis` | A row of separate cards, four across from the frame width, two then one on a phone. Each `Kpi` keeps `label`, `value`, `of` and `note`, and gains optional `icon` (a lucide icon in a tinted square), `tone` (`positive` colours the figure green) and `meter` (`{value, max}`, drawn with `Meter`). Existing callers keep working. |
| `Panel` | 12px radius, thin border, and an optional `icon` beside the title, in the orange. |
| `Rows` (new) | Key-value rows split by light rules, an optional icon by each key. `stacked` puts the value under the key, for narrow panes. Built from `Rows` in `routes/channels/parts.tsx`, which CO-216 then removes, since the channels, connections, lead and inbox screens use it. |
| `Tabs` (new) | A tablist with an orange underline on the current tab and a count pill per tab. The lead page, campaign, approvals, channels and connections screens use it. |
| `Pill` | 6px radius instead of round; tone `accent` (orange tint) is new, for "Drafted for you" and "Answer drafted" only. |
| `Meter` | Orange fill on the screen's main limit, grey otherwise, as before. |
| `Button` | `primary` is the orange fill with white ink; `outline` and `ghost` as before; 8px radius. |
| `Empty`, `Field`, `SequenceStrip`, `Mark` | Take the new tokens; no change in what they do. The strip's reply mark is orange. |

## 7. Screens

| Screen | What changes (mockup) |
|---|---|
| One agent's overview | Header with the Running or Paused pill. Four metric cards: first contacts today against the email channel's cap (meter), replies and positive replies in the period (positive in green), model spend today against the budget (grey meter). Needs you as a panel of rows. A campaigns summary read from `GET /api/agents/{id}/campaigns?days=30`. Pipeline, channels and sequences in flight kept (`overview.html`). |
| Inbox | The R10 Alerts panel on top, then three panes: the replies with the class chips; the thread (the lead's conversation, the earlier emails folded) with the drafted answer as "Drafted for you", approved here or edited in Approvals, and "Write my own"; the lead pane with its fields, everything that happened and the note box. The thread and the lead pane read `GET /api/agents/{id}/leads/{lid}`; the chosen reply is `?reply=` (`inbox.html`). |
| A campaign | Header with the status and trust pills. Tabs: Sequence, Angles, Who and where, Trust, with counts. The sequence as a numbered timeline: each step a card with its day, the gap since the step before, and its brief; steps 2 and 3 marked as replies in email 1's thread (R10). Replies by step under it. One Save button for every tab (`campaign.html`). |
| Channels and Connections | The two screens' tabs. Channels: Working and Ramping up pills, metric cards for first contacts today (meter), bounces and stop requests in 14 days and the last send, the email panel as rows, the 14-day table. Connections: each mailbox as a health card (state and Connected pills, rows, today's sends with a meter and the ramp day), domain authentication (MX, SPF, DKIM, DMARC, reverse name, the test), the ramp, the mail server, the model (`channels.html`, `connections.html`). |
| Leads and a lead | Leads: header with Download, four metric cards from `summary`, the table in a panel with its filters, add and import below. A lead: the header's pills, `Tabs`, the rail as panels with `Rows`. The drafted answer moves to `routes/leads/DraftedAnswer.tsx` so the inbox can use it (`leads.html`). |
| Approvals | The queue's filters as chips with counts, rows with the urgent pill, the current row marked in orange; the item's header with its actions, the emails as `Tabs` (`approvals.html`). |
| Sign in, setup, first run | The card on the warm ground; the primary button full width (`signin.html`). |
| Every other screen | Takes the shell, tokens and components from CO-213; CO-221 fixes what still looks like R8. |

## 8. A phone, at 390 px

- The sheet fills the screen with no ground around it. The top bar has the menu button, the breadcrumb and the account; the toggle and history buttons are hidden.
- **The sidebar becomes a drawer** from the left over a `--scrim`, closed by the scrim, by Escape and by moving to another page.
- **The inbox shows one pane at a time:** the replies; a reply opens the thread with "Replies" to go back; "Lead details" opens the lead pane with "Conversation" to go back. Between 861 and 1279 px the lead pane is behind the same button.
- Approvals keeps its queue-or-item behaviour. Metric cards go two across, then one below 560 px. Tables scroll inside their panel.

## 9. Coding standards §10, changed

Owner decision 2026-12-25. In "The design's rules" (coding-standards §10):

- "one near-black primary button per screen" becomes **one accent-coloured primary button per screen**.
- "colour only on data and status" becomes **colour only on data, status, navigation state, count badges and step numbers**.
- Added: **small icons in tinted squares are allowed on metric cards.**
- "no shadows at rest" is kept; a focus ring, the drawer's scrim and a 1px ring on the pressed segment are not shadows.
- "Tokens, not values": the approved design is now `design/web-r11/` and its `tokens.css`.

Every other §10 rule is kept: no gradients, tabular figures on numbers, sentence case (the sidebar's group labels included), labels on every control. CO-213 makes this change to coding-standards.md and points `design/README.md` at `design/web-r11/`.

## 10. What does not change

- **No API or business-logic change.** The server decides everything; every screen shows the server's words and its field errors.
- **Text from a lead, a site or a model is text.** No `dangerouslySetInnerHTML`.
- **The agent ID comes from `agentOf(location.pathname)`.** Any other ID from the path, the inbox's `?reply=` included, must be a whole number before it reaches an API path.
- **No secrets in the browser.** A secret field still sends a value and shows only whether one is set.
- **Tests:** Vitest for logic that is easy to get wrong; screens proved by screenshots at 1440 px light and dark and at 390 px. `npm run typecheck` and `npm test` before every PR.
- The stack: no new dependency, no state, chart, CSS-in-JS or form library.

## 11. Tasks, waves and routing

Nine tasks, each on `claude-high`. Each task file in `docs/tasks/` holds its exact `owns` and its named tests.

- **Ownership:** tasks in one wave share no file but the shared registries (`web/src/routes.tsx`, `web/src/nav.ts`, append-only). CO-213 is alone in wave 64 and adds `group` to the existing `nav.ts` entries, the one edit that is not an append.
- **CO-220, the inbox, is in wave 66** because it uses `DraftedAnswer`, which CO-217 moves out of `Lead.tsx`.

| ID | Title | Wave | Difficulty | Profile | Depends on |
|---|---|---|---|---|---|
| CO-213 | The new look's foundation: tokens, the shell and the shared components | 64 | D3 | claude-high | 212 |
| CO-214 | The overviews and Needs you in the new look | 65 | D2 | claude-high | 213 |
| CO-215 | Campaigns in the new look: tabs and the sequence timeline | 65 | D3 | claude-high | 213 |
| CO-216 | Channels and Connections in the new look: email and mailbox health | 65 | D2 | claude-high | 213 |
| CO-217 | Leads and a lead in the new look, and the filters that forget | 65 | D2 | claude-high | 213 |
| CO-218 | Approvals in the new look | 65 | D2 | claude-high | 213 |
| CO-219 | Sign-in, setup and first run in the new look | 65 | D2 | claude-high | 213 |
| CO-220 | The inbox in three panes | 66 | D3 | claude-high | 217 |
| CO-221 | Every screen in the new look: the screenshot pass | 67 | D3 | claude-high | 214–220 |

**Exit check (CO-221):** every route, in both scopes, at 1440 px light and dark and at 390 px, attached to the PR, with no screen left in R8's look; `npm run typecheck`, `npm test` and `make verify` green.

## 12. Calls made while writing this, for the PM to check

- **The overview's fourth card is model spend, not a bounce rate.** `GET /api/agents/{id}/overview` has no bounce rate, and R11 adds no field. Bounces stay on Channels, as a 14-day count.
- **A mailbox's health has no bounce rate, reply rate or blocklist status.** The connections route gives each mailbox its state, its 7-day bounce and stop sentence, today's sends against its cap and its ramp day; the mockup shows those. A blocklist shows only as a pause reason, as today.
- **"Sent today" on the overview is first contacts,** the email channel's `first_today` of `first_cap`, the count the cap applies to.
- **The inbox has no Sent tab:** no route lists sent mail. The list is the replies route's, with its class chips.
- **The drafted reply is not edited in the inbox.** `internal/inbox/reply.go` submits each drafted answer for approval; the thread shows it with "Approve and send" (through the approvals route and the guard), "Edit or reject in Approvals" and "Write my own", as the lead page does.
- **A campaign step has a brief, not a subject and body.** The agent writes each lead's emails from the brief, so the timeline shows the brief, and "Re: email 1's subject" for steps 2 and 3.
- **The campaign's tabs split one form.** One Save button saves every tab; a field error in a hidden tab marks that tab.
- **The breadcrumb stops at the section,** so the shell needs no page to tell it an item's name.
- **Group labels stay in sentence case,** against the reference's capitals, to keep §10's rule.
- **The mark turns orange,** so the product has one brand colour.

## 13. Left to the builder

- The exact Tailwind classes, and how `PageHeader`, `Tabs` and `Rows` take their props, inside §5 and §6.
- How the collapsed sidebar shows a badge (a dot is enough).
- The icon chosen for each metric card and panel, from `lucide-react`.
- Whether a screen's header actions wrap or stack on a phone.
