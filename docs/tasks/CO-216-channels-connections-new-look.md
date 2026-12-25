---
id: CO-216
title: Channels and Connections in the new look: email and mailbox health
milestone: R11
wave: 65
priority: P1
size: M
area: webapp
difficulty: D2
profile: claude-high
reviewers: []
depends_on: [CO-213]
owns: [web/src/routes/channels/**, web/src/routes/connections/**]
---

## Context
CO-213 gave every screen the R11 tokens, shell and shared components. Channels and Connections are where the owner sees whether email is healthy. Their mockups are `design/web-r11/channels.html` and `design/web-r11/connections.html`.

What exists:
- Both screens share `PageHead` (`routes/channels/parts.tsx`): the title, a sentence, buttons and links between the two screens. `parts.tsx` also has a key-value `Rows`, which CO-213 rebuilt as `components/Rows.tsx`.
- `GET /api/agents/{id}/channels`: email's status, reason, last send, `first_sent` of `first_cap`, the `ramp` text (empty once the ramp is over), today's follow-ups and replies, the sends of unknown outcome, the browser and social channels, and 14 days of bounces and stop requests with their totals.
- `GET /api/agents/{id}/connections`: the model, each mailbox (its way, state and tone, a note, today's first contacts of its cap, the ramp day as `sent_note`, whether it is paused, its password's `SecretState`, a warning), the ramp note, the mail server, each own-server domain's checks (MX, SPF, DKIM, DMARC, reverse name) and test, and publishing.
- There is no bounce rate, reply rate or blocklist status for a mailbox (architecture-r11 §12).

## Target
Channels and Connections in the R11 look, with email's health as metric cards and each mailbox as a health card (architecture-r11 §7).

## Change
1. **Both screens:** `PageHeader`, and `Tabs` as links between Channels and Connections in place of `PageHead`'s links. Remove `Rows` from `parts.tsx`; use `components/Rows`.
2. **Channels' header:** email's pill (`emailPill`), a neutral "Ramping up" pill while `email.ramp` is not empty, the headline sentence, and the same buttons as today.
3. **Channels' metric cards** (`Kpis`): "First contacts today", `first_sent` of `first_cap` with a meter and the `ramp` text as its note; "Bounces, 14 days" (`bounce_total`); "Stop requests, 14 days" (`stop_total`); "Last send" (`last_success`).
4. **Channels' panels:** the unresolved sends as the warning banner they are; the Email panel as `Rows` with icons; the 14-day table; the browser channel cards and social publishing as `Panel`s with icons.
5. **Connections' mailboxes:** each mailbox is a card: the address, its state pill in the server's tone, a "Connected" pill when its password is kept, Test sign-in and Remove or Resume, then `Rows` (How it sends, Health with the server's note, Password with its saved label) beside today's sends as a `Meter` with `sent_note` under it, and the warning when there is one. Add a mailbox opens the form below.
6. **Connections' other panels:** Domain authentication (each domain's state, checks and test, as today), The ramp (`ramp_note` and each mailbox's `sent_note`), the mail server (host, address, today's sends against the ceiling as a `Meter`), the model and publishing, each a `Panel` with an icon.

## Interfaces
- **Consumes:** the channels and connections routes and their actions, as they are.
- **Produces:** nothing new.

## Constraints
- No API change: nothing under `internal/` changes. Every word about a state, a pause or a check is the server's; the browser decides no tone.
- Secrets stay write-only: a key or password shows only whether it is kept and since when (`SecretField`, `savedLabel`), never a value.
- The agent ID comes from `agentOf(location.pathname)` (`useAgent`); a mailbox ID goes into a path only as the number the server sent; a domain is encoded as today.
- No new dependency. Every file stays under 400 lines.
- Screens: screenshots at 1440 px (light and dark) and 390 px of Channels (working and ramping, stopped, with a send of unknown outcome) and Connections (a healthy mailbox, a ramping one, a paused one, a domain not ready).
- Touch only the paths in `owns`, plus the shared registry files, append-only: `web/src/routes.tsx`, `web/src/nav.ts`. If a test outside `owns` fails because of this change, `ask`; don't edit it.
- Names come from [architecture-r11.md](../architecture-r11.md). If a name you need is missing, `ask`.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `Channels.test.tsx`: "first contacts today show against today's cap with a meter"; "the Ramping up pill shows only while the server reports a ramp".
- [ ] `Mailboxes.test.tsx`: "a mailbox shows Connected only when its password is kept"; "a paused mailbox offers Resume and not Remove".
- [ ] The existing `headline.test.ts`, `Channels.test.tsx` and `secret.test.ts` tests pass.
- [ ] Screenshots as in Constraints, beside `design/web-r11/screenshots/channels-*` and `connections-*`.
- [ ] `npm run typecheck && npm test -- --run` pass in `web/`.
- [ ] `make verify` is green.

## References
architecture-r11 §7, §12 · design/web-r11/channels.html, connections.html · CO-159, CO-201
