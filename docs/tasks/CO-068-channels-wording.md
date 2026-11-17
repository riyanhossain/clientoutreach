---
id: CO-068
title: The Channels screen points to Connections, never to a file
milestone: R3
wave: 22
priority: P1
size: S
area: web
difficulty: D1
profile: claude-sonnet
reviewers: []
depends_on: [CO-061]
owns: [internal/web/channels.go, internal/web/channels_test.go, internal/web/templates/channels/channels.html]
---

## Context
Found by CO-061 (#221). Since R2 nobody edits a file (PRD-v2 §12.2), and since CO-061, mailboxes are added on the Connections screen. The Channels screen still says "Fill in secrets.env", "The details go in secrets.env" and "The password lives in secrets.env on this Mac", which is wrong for every owner, and on Linux too.

## Target
`internal/web/channels.go` and `templates/channels/channels.html`.

## Change
1. Wherever the screen or its messages mention `secrets.env`, say instead that mailboxes are added and tested on the Connections screen, with a link to `/settings/connections`.
2. The line about where the password lives says that passwords are kept in the bot's own store and never shown, with no file name and no platform.

## Interfaces
None.

## Constraints
- Wording and the link only; no behaviour change.
- Plain words, with no file paths or container names on screen.

## Ownership
May edit the paths in `owns`.

## Acceptance
- [ ] `TestChannelsNeverMentionsAFile`: no page or message from the Channels screen contains `secrets.env`.
- [ ] `TestChannelsLinksToConnections` when email isn't set up.
- [ ] `make verify` is green.

## References
PRD-v2 §12.2 · CO-061 (#221)
