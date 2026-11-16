---
id: CO-038
title: One-line install on macOS and Linux, the Compose stack and the upgrade
milestone: R2
wave: 12
priority: P0
size: M
area: deploy
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-036]
owns: [docker-compose.yml, internal/fleet/web/server.go, internal/fleet/web/healthz_test.go, internal/fleet/app/app.go, internal/fleet/app/app_test.go, internal/fleet/app/poller.go, internal/fleet/app/instance.go, internal/fleet/docker/client.go, internal/fleet/docker/client_test.go, internal/fleet/web/*_test.go, .env.example, .gitignore, deploy/**, scripts/fleet/**, install.sh, docs/guide/**, docs/runbooks/fleet-install.md]
---

## Context
Anyone with Docker on a Mac or a Linux machine installs the product with one pasted line and never edits a file ([PRD-v2 §12.1 and §12.3](../PRD-v2.md#121-installing)). The owner of the existing version 1 bot moves it in without losing anything ([PRD-v2 §12](../PRD-v2.md#12-running-it), [architecture-fleet §3 and §12](../architecture-fleet.md#3-containers)). Nothing may open a window, and nothing may be reachable from another machine.

## Target
`docker-compose.yml`, `.env.example`, `deploy/`, `scripts/fleet/`, `docs/runbooks/fleet-install.md`.

## Change
1. **Check the current documentation first** for Docker Compose and for the socket proxy image you choose (which calls it can allow and how). Name both, with the image tag pinned, in the PR.
2. **`docker-compose.yml`** with the services, volumes, labels and commands in architecture-fleet §3:
   - `fleet` publishes `127.0.0.1:7878:7878`; its internal API port is not published;
   - `bot-N` publishes `127.0.0.1:780N:7878`, mounts `bot-N-data` at `/data` and `./secrets/bot-N.env` read-only, and sets `OUTREACH_BOT_SLOT`, `OUTREACH_FLEET_URL=http://fleet:7870`, `OUTREACH_SECRETS`;
   - `docker-proxy` mounts the Docker socket read-only and allows only listing, inspecting, stats, start, stop and restart; it publishes nothing;
   - networks as in architecture-fleet §3: `control` (`fleet`, `docker-proxy`) and one `bot-N-net` per bot (`bot-N`, `fleet`); no service joins the default network;
   - every service: `restart: unless-stopped`, `TZ` and `OUTREACH_FLEET_TOKEN` from `.env`, a memory limit (256 MB for a bot, 256 MB for the fleet), no added capabilities, a read-only root filesystem with `/data` and `/tmp` writable.
3. **`.env.example`** listing `TZ` and `OUTREACH_FLEET_TOKEN` with comments and no real values.
4. **`install.sh`**, the one line the owner runs (`sh install.sh` from a checkout while the repository is private; the same script serves a download later):
   - works on macOS and Linux, on Intel/AMD and ARM, in plain POSIX `sh`;
   - checks for Docker and the Compose plugin and, if either is missing, says in one sentence how to get it on this system, then stops;
   - creates `.env` with a random token and the machine's time zone if missing, and `secrets/` with mode `700` and empty `bot-N.env` files with mode `600`; never overwrites an existing file;
   - builds the image, starts the stack, waits for the fleet's `/healthz`, and prints the address to open;
   - run again, it rebuilds and restarts without touching any volume. `--uninstall` stops and removes the containers and says where the data volumes are, without deleting them.
5. **`scripts/fleet/upgrade-from-v1.sh`**: refuses to run while the version 1 service is loaded; copies the version 1 data directory into the `bot-1-data` volume and its `secrets.env` to `secrets/bot-1.env`; leaves the original in place; prints the next step. `--dry-run` prints what it would do.
6. **`docs/guide/install.md`**, written for someone who has never used a terminal: getting Docker on macOS and on Linux; the one line; opening the address; what the first run will ask for; making the stack start with the machine on each system; upgrading; stopping; where the data lives and how to back it up and restore it; and a short "if something does not start" list in plain words. Keys and passwords are entered on screen (CO-040), so the guide never asks the reader to edit a file.
7. **`docs/runbooks/fleet-install.md`**, for the version 1 owner: `upgrade-from-v1.sh`, and reading logs.

## Interfaces
- **Consumes:** the image from CO-031 and the `fleet` command from CO-036.
- **Produces:** a stack the owner starts with `docker compose up -d`, and the two scripts.

## Constraints
- **No port is published on anything but `127.0.0.1`.**
- Nothing in the repository holds a secret; `secrets/` and `.env` are git-ignored (add them).
- The scripts are POSIX shell, pass `shellcheck`, are safe to run twice, and use nothing specific to one Docker runtime or to macOS.
- The image is built for the machine's own processor family; nothing assumes Apple silicon.
- The upgrade never deletes or changes version 1's files.
- Do not install or start anything on the owner's behalf from a worker session; the runbook is for the owner.

## Ownership
May edit the paths in `owns` and the shared registry files.

## Acceptance
- [ ] `docker compose config` succeeds and its output shows every published port bound to `127.0.0.1` (paste the port lines).
- [ ] `TestComposePublishesOnlyLoopback`: a Go test that parses `docker-compose.yml` and fails on any other published address, any privileged service, a bot without its own volume, or a bot that shares a network with another bot or with `docker-proxy`.
- [ ] `install.sh` run twice creates each file once, keeps the first token, and leaves volumes untouched; the secrets files have mode `600`. `shellcheck install.sh scripts/fleet/*.sh` is clean.
- [ ] `TestInstallScriptIsPortable`: the script runs under `sh` with a stub `docker` on the path, on Linux in CI, and reports missing Docker with the right hint for `uname` values `Darwin` and `Linux`.
- [ ] Evidence in the PR from **both** a Mac and a Linux machine or container: a clean install reaches a healthy fleet and prints the address.
- [ ] `upgrade-from-v1.sh --dry-run` against a fixture data directory lists the copies and changes nothing; a real run in a temp setup produces a bot-1 volume the instance opens.
- [ ] Evidence in the PR: on the worker machine, `docker compose up -d` with a test token brings `fleet` and `bot-1` to healthy, `http://127.0.0.1:7878/healthz` answers, and `docker compose down` removes them. No secrets files are created outside a temp directory.
- [ ] The guide and the runbook cover every step listed above, and the guide contains no step that edits a file by hand.

## References
[PRD-v2 §12](../PRD-v2.md#12-running-it) · [architecture-fleet §3, §12](../architecture-fleet.md#3-containers)
