---
id: CO-097
title: Postiz in the Compose stack, created but not started
milestone: R5
wave: 31
priority: P0
size: M
area: deploy
difficulty: D3
profile: agy-neon-high
reviewers: []
depends_on: [CO-094]
owns: [Dockerfile, docker-compose.yml, install.sh, .env.example, deploy/**, docs/runbooks/fleet-install.md]
---

## Context
Postiz is the heaviest part of the stack. It brings its own database, cache and workflow engine, so it stays optional per installation (PRD-v2 §11.1 and §17; invariant R5-8). This task adds it to the Compose stack, created at install but never started by the install. The fleet starts it on the owner's button (CO-102, CO-104). Use the facts CO-094 confirmed in `docs/runbooks/social-publishing.md`. Names and rules: architecture-fleet §3 and §15.1.

## Target
`docker-compose.yml`, `install.sh`, `.env.example`, the deploy tests, and one paragraph in `docs/runbooks/fleet-install.md`.

## Change
1. **Services**, from CO-094's Facts section:
   - `postiz` and the services it needs, in the Compose profile `publishing`;
   - images pinned to the confirmed versions;
   - labels `outreach.role: service` and `outreach.group: publishing`;
   - a fixed `container_name`, a memory limit, and `restart: unless-stopped`.
   - Harden each one as far as its image allows. Say in the PR which can't run read-only or without capabilities, and why.
2. **No publishing service publishes a port** (invariant 13). The upstream example publishes Temporal's ports; leave them out.
3. **Networks**, as in architecture-fleet §15.1: `publish-net` (fleet and postiz), `postiz-net` (postiz and its own services), and `postiz` on each `bot-N-net`. No bot shares a network with another bot.
4. **Volumes:**
   - Postiz's data volumes;
   - `publishing-config`, read-write in `fleet` at `/publishing` and read-only in `postiz` at `/config`.
   - `postiz` reads `/config/postiz.env` at start, when it exists, before running the image's own entrypoint unchanged.
5. **Environment:**
   - Postiz's own, as in architecture-fleet §15.1, with its secrets from `.env`;
   - `OUTREACH_POSTIZ_API` on every bot;
   - `OUTREACH_POSTIZ_UI` and `OUTREACH_PUBLISHING_DIR` on the fleet.
   - The fleet also publishes `127.0.0.1:7809:7878`.
6. **`install.sh`:**
   - adds `POSTIZ_JWT_SECRET`, `POSTIZ_DB_PASSWORD` and `TEMPORAL_DB_PASSWORD` to `.env` when missing (32 random bytes in hex, as the tokens are);
   - creates the publishing containers without starting them, and says in one plain line how much disk they take;
   - on a re-run, neither starts nor stops them and keeps their data.
   - The fleet's `depends_on` doesn't include them.
7. **`fleet-install.md`:** one paragraph saying publishing is optional and off, pointing to `social-publishing.md`.

## Interfaces
- **Consumes:** CO-094's Facts; the names in architecture-fleet §3 and §15.1.
- **Produces:**
  - the Compose services and profile, the label `outreach.group: publishing`;
  - networks `publish-net` and `postiz-net`, the volume `publishing-config`;
  - the `.env` keys above, and port 7809 on the fleet.

## Constraints
- Nothing in the product path depends on macOS or on one Docker runtime. Check on the runtimes the deploy tests already cover.
- A machine that never turns publishing on runs exactly as before, apart from the images on disk.
- Never contact a real person or a live account; tests use in-process fakes.

## Ownership
May edit the paths in `owns` and the shared registry files. Ask the coordinator before touching anything else.

## Acceptance
- [ ] `TestPublishingIsCreatedNotStarted`
- [ ] `TestPublishingServicesCarryRoleAndGroupLabels`
- [ ] `TestNoPublishingServicePublishesAPort` (and 7809 is the fleet's, on 127.0.0.1)
- [ ] `TestNoBotSharesANetworkWithAnotherBot` (with `postiz` added)
- [ ] `TestRerunKeepsPublishingStateAndData`
- [ ] `TestInstallWritesPostizSecretsOnce`
- [ ] `docker compose config` passes with and without the `publishing` profile
- [ ] `make verify` is green.

## References
PRD-v2 §11.1, §12 and §17 · architecture-fleet §2, §3, §10 (invariants 12 and 13) and §15.1 · docs/runbooks/social-publishing.md
