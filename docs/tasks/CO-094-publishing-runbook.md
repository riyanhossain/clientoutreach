---
id: CO-094
title: The social publishing runbook, and Postiz's facts confirmed
milestone: R5
wave: 30
priority: P0
size: M
area: docs
difficulty: D2
profile: agy-carbon-high
reviewers: []
depends_on: [CO-089]
owns: [docs/runbooks/social-publishing.md]
---

## Context
Posts go out through Postiz, self-hosted on the owner's machine (PRD-v2 §11.1 and §15). PRD-v2 §15 requires its licence, upkeep, memory and interface to be confirmed before any task depends on it. The Compose task (CO-097) and the fleet's network setup (CO-102) build on what this task confirms. Connecting real networks is the owner's step, from this runbook; no agent ever signs in to a real account. Names and rules: architecture-fleet §15.

Some networks are not free in practice:
- LinkedIn through Postiz needs LinkedIn's Advertising API access (granted by request form) and a developer app tied to a LinkedIn Page.
- Meta's networks need app review, and Facebook posting needs a Page.
- X charges per post.

Say so plainly. These are the owner's decisions, not the product's.

## Target
`docs/runbooks/social-publishing.md`, a new file.

## Change
1. **Confirm from current official sources** (docs.postiz.com, the gitroomhq/postiz-app and postiz-docker-compose repositories, each network's developer documentation). Cite each fact with its source and the date you read it. Confirm:
   - **Postiz itself:**
     - its licence, and whether anything R5 needs is paid or cloud-only;
     - a released version to pin, and its image;
     - every service it needs (PostgreSQL, Redis, Temporal, and whether Temporal works without Elasticsearch);
     - memory and disk with five workspaces and nothing posting.
   - **Accounts and keys:** whether one user can hold several workspaces (organizations), each with its own public API key, while `DISABLE_REGISTRATION` is `true`.
   - **Plain http:** whether Postiz works on `http://127.0.0.1:7809` with the environment in architecture-fleet §15.1, whether that needs `NOT_SECURED`, and what its own cookies look like (name, `Domain`, `SameSite`, `Secure`).
   - **Sign-in callbacks:** each network's callback path, and whether Postiz checks OAuth `state`.
   - **The public API:** create post "now", a post's state and link, the rate limit.
   - **Bluesky:** app passwords.
   - **Mastodon:**
     - the app-registration call and the scopes Postiz needs;
     - that `MASTODON_URL` allows one server per installation;
     - the server's rules on automated accounts.
   - **LinkedIn:**
     - the developer app's products and scopes;
     - the Advertising API access request;
     - the Page association;
     - whether an `http://127.0.0.1` redirect is accepted.
   - **Meta and X:** what each would need today, and its cost.
   - **If a fact contradicts architecture-fleet §15, stop and `ask`.** Examples: no key per workspace, a paid feature, or no way to work on 127.0.0.1. Don't plan around it.
2. **Write the runbook** for someone who isn't an engineer:
   - what publishing is and what it costs in memory and disk;
   - turning it on from the fleet's Publishing screen;
   - creating the owner's Postiz account in the publisher, and one workspace per bot;
   - connecting Bluesky (an app password);
   - setting up Mastodon (the server address on the Publishing screen, then signing in from the bot's workspace), and ticking the server's "automated account" box;
   - LinkedIn, as an optional step with its requirements stated plainly;
   - copying each workspace's key into its own bot's Connections screen, and choosing networks and posts per week;
   - approving the week on Posts;
   - what stops a network and how to resume it;
   - turning publishing off.
3. **A "Facts" section** at the end, for CO-097 and CO-102: pinned images and versions, the services and their order, environment names, internal ports, the callback paths, the Mastodon scopes.

## Interfaces
- **Consumes:** architecture-fleet §15 (screens, routes, settings, networks).
- **Produces:** `docs/runbooks/social-publishing.md`, and the confirmed Postiz facts that CO-097 and CO-102 use.

## Constraints
- Docs only.
- No real account, handle, address or key anywhere; use example.com and `@example` names.
- No step may edit a file or type a command after the install line.
- Never contact a real person or a live account. Reading public documentation is fine; signing up or signing in is not.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Every fact about Postiz and each network cites a source and a date
- [ ] Each network says whether it is free, and whether it needs a business account, a Page or an app review
- [ ] A reader can follow it without editing a file or typing a command
- [ ] `make verify` is green.

## References
PRD-v2 §11.1, §15, §16, §17 and §18 · architecture-fleet §15
