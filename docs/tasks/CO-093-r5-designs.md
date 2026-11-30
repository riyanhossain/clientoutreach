---
id: CO-093
title: Designs for posts, publishing connections and the fleet's Publishing screen
milestone: R5
wave: 30
priority: P1
size: M
area: design
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-089]
owns: [design/build.mjs, design/out/posts.html, design/out/connections.html, design/out/channels.html, design/out/approvals.html, design/out/fleet-publishing.html, design/out/fleet.html, design/README.md, design/styles.css]
---

## Context
R5 adds screens the approved design doesn't have yet: a bot's weekly posts, its publishing connection, its networks on Channels, and the fleet's Publishing screen. Screens are built from the files in design/out, so they come first. The owner may be a designer or a marketer, never assumed to be an engineer. Names and rules: architecture-fleet §15.

## Target
The design files in `owns`.

## Change
1. **`posts.html`** (new, `GET /posts` in a bot):
   - The week waiting for the owner. Each post shows its day and time, its networks, its length against each network's limit, any problem or missing fact, Edit and Reject.
   - "Approve the week".
   - Approved posts to come, with Cancel.
   - Published posts with their links, and failed or cancelled ones with the reason.
   - One line saying posts always wait for the owner and never mention anyone.
2. **`connections.html`**, a new Publishing panel:
   - the publisher key: write-only, "Set on 3 Dec", Replace and Test;
   - the accounts the test found, per network;
   - which networks this bot posts to (a network without exactly one account can't be chosen, and says why);
   - posts per week.
3. **`channels.html`:**
   - a row per network (Bluesky, Mastodon, LinkedIn) with its state, today's posts against the cap, the stop reason in plain words ("Sign in to Mastodon again in the publisher"), and Resume;
   - an unresolved post in the unresolved list, with "It went out" and "It did not".
4. **`approvals.html`:** a card, "5 posts for the week of 7 Dec are waiting", linking to Posts.
5. **`fleet-publishing.html`** (new, `GET /publishing` on the fleet):
   - Publishing off or on, with Turn on and Turn off;
   - what it costs in memory, and its containers' state and memory;
   - Mastodon setup (the server address) and LinkedIn setup (client ID and secret, write-only);
   - "Open the publisher";
   - for each network, in plain words, what it needs: Bluesky an app password; Mastodon one server for every bot; LinkedIn its own developer app, a LinkedIn Page and LinkedIn's approval; Facebook, Instagram and Threads not offered (app review); X not offered (paid).
6. **`fleet.html`:** posts in a bot row's "Today's work", and "posts to approve" in Needs you.
7. Keep the existing tokens and components, in light and dark. Update the screens table in `design/README.md`.

## Interfaces
- **Consumes:** the names in architecture-fleet §15 (routes, states, stop reasons).
- **Produces:** the design files above, which CO-098, CO-103, CO-104 and CO-105 build from.

## Constraints
- Design only: no Go code.
- Plain words for someone who isn't an engineer. Don't show container names, file paths or variable names on screen. Call Postiz "the publisher (Postiz)" where it must be named.
- Never contact a real person or a live account; sample handles and links use example.com and `@example` names.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] The six files render in light and dark; screenshots in the PR
- [ ] Every post and target state, and every stop reason in architecture-fleet §15.4, has a place on screen
- [ ] `make verify` is green.

## References
PRD-v2 §11.1, §13 and §16 · architecture-fleet §15 · design/README.md
