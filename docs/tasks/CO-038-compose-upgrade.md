---
id: CO-038
title: Compose stack, upgrade from version 1 and install runbook
milestone: R2
wave: 12
priority: P0
size: M
area: deploy
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-036]
owns: [docker-compose.yml, .env.example, .gitignore, deploy/**, scripts/fleet/**, docs/runbooks/fleet-install.md]
---

## Context
The owner runs the whole fleet with one command on a Mac with OrbStack, and moves the existing version 1 bot into it without losing anything ([PRD-v2 §12](../PRD-v2.md#12-running-it), [architecture-fleet §3 and §12](../architecture-fleet.md#3-containers)). Nothing may open a window, and nothing may be reachable from another machine.

## Target
`docker-compose.yml`, `.env.example`, `deploy/`, `scripts/fleet/`, `docs/runbooks/fleet-install.md`.

## Change
1. **Check the current documentation first** for Docker Compose and for the socket proxy image you choose (which calls it can allow and how). Name both, with the image tag pinned, in the PR.
2. **`docker-compose.yml`** with the services, volumes, labels and commands in architecture-fleet §3:
   - `fleet` publishes `127.0.0.1:7878:7878`; its internal API port is not published;
   - `bot-N` publishes `127.0.0.1:780N:7878`, mounts `bot-N-data` at `/data` and `./secrets/bot-N.env` read-only, and sets `OUTREACH_BOT_SLOT`, `OUTREACH_FLEET_URL=http://fleet:7870`, `OUTREACH_SECRETS`;
   - `docker-proxy` mounts the Docker socket read-only and allows only listing, inspecting, stats, start, stop and restart; it publishes nothing;
   - every service: `restart: unless-stopped`, `TZ` and `OUTREACH_FLEET_TOKEN` from `.env`, a memory limit (256 MB for a bot, 256 MB for the fleet), no added capabilities, a read-only root filesystem with `/data` and `/tmp` writable.
3. **`.env.example`** listing `TZ` and `OUTREACH_FLEET_TOKEN` with comments and no real values.
4. **`scripts/fleet/init.sh`**: creates `.env` with a random token if missing, creates `secrets/` with mode `700` and empty `bot-N.env` files with mode `600`, and prints what to fill in. It never overwrites an existing file.
5. **`scripts/fleet/upgrade-from-v1.sh`**: refuses to run while the version 1 service is loaded; copies the version 1 data directory into the `bot-1-data` volume and its `secrets.env` to `secrets/bot-1.env`; leaves the original in place; prints the next step. `--dry-run` prints what it would do.
6. **`docs/runbooks/fleet-install.md`**, for the owner, in order: what is needed (OrbStack, this repository); `init.sh`; putting each bot's OpenRouter key and mailbox password in its secrets file; `docker compose up -d`; opening `http://127.0.0.1:7878/`; upgrading from version 1; making the stack start at login; reading logs; stopping everything; backing up and restoring a bot's volume; what to do when the fleet screen shows a bot unreachable.

## Interfaces
- **Consumes:** the image from CO-031 and the `fleet` command from CO-036.
- **Produces:** a stack the owner starts with `docker compose up -d`, and the two scripts.

## Constraints
- **No port is published on anything but `127.0.0.1`.**
- Nothing in the repository holds a secret; `secrets/` and `.env` are git-ignored (add them).
- The scripts are POSIX shell, pass `shellcheck`, and are safe to run twice.
- The upgrade never deletes or changes version 1's files.
- Do not install or start anything on the owner's behalf from a worker session; the runbook is for the owner.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `docker compose config` succeeds and its output shows every published port bound to `127.0.0.1` (paste the port lines).
- [ ] `TestComposePublishesOnlyLoopback`: a Go test that parses `docker-compose.yml` and fails on any other published address, any privileged service, or a bot without its own volume.
- [ ] `init.sh` run twice creates each file once; the secrets files have mode `600`.
- [ ] `upgrade-from-v1.sh --dry-run` against a fixture data directory lists the copies and changes nothing; a real run in a temp setup produces a bot-1 volume the instance opens.
- [ ] Evidence in the PR: on the worker machine, `docker compose up -d` with a test token brings `fleet` and `bot-1` to healthy, `http://127.0.0.1:7878/healthz` answers, and `docker compose down` removes them. No secrets files are created outside a temp directory.
- [ ] The runbook covers every step listed above.

## References
[PRD-v2 §12](../PRD-v2.md#12-running-it) · [architecture-fleet §3, §12](../architecture-fleet.md#3-containers)
