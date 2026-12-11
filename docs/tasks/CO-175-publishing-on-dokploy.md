---
id: CO-175
title: Publishing works on a server deployed by Dokploy
milestone: R8
wave: 50
priority: P1
size: M
area: deploy
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-160]
owns: [docker-compose.yml, deploy/**, docs/guide/install.md, docs/runbooks/social-publishing.md]
---

## Context
CO-160 (#485) found the following:
- On a computer, `install.sh` is the only thing that creates the publishing containers: `docker compose --profile publishing create --no-recreate postiz-postgres postiz-redis temporal-postgresql temporal postiz`.
- Dokploy deploys the Compose app with `docker compose up` and no `publishing` profile. So those images are never pulled, the containers and `postiz-net` never exist, and `publish.Service.On` fails with "no publishing containers found".
- Project and network names are not the problem: `container_name` is fixed, the list filters only on the `outreach.role` label, and the Docker proxy's start rule matches any name.

The owner's VPS runs Dokploy (architecture-web §8), so publishing must work there.

## Target
The Compose file, the deploy tests, and the guide's Dokploy section.

## Change
1. Read Dokploy's current documentation, and its source where the docs are silent, on how it runs a Compose app:
   - the exact `docker compose` command and flags (`-p`, `--remove-orphans`, profiles);
   - whether that command can be changed per app;
   - which environment it passes.
   Record what you found, with links, in the PR.
2. Choose the simplest way for the publishing containers to exist after a Dokploy deploy, and to survive a redeploy, while keeping all three of these:
   - **R5-8:** publishing stays off by default. Nothing starts the publisher until the owner turns it on.
   - **The Docker proxy:** it never gains the right to create containers. Creating containers stays outside `outreach`.
   - **No fork:** the owner deploys this repository's Compose file unchanged. Settings go only in Dokploy's own fields: environment, domains, and the command if Dokploy lets you change it.
   `ask` the coordinator with your choice, and the one or two you rejected, before you build it.
3. Build it. Update the guide's Dokploy section: remove "publishing is not ready there yet" and give the steps in plain words.

## Constraints
- Never contact a real person or a live account.
- Don't touch the owner's VPS. Prove it locally by running the exact Compose commands Dokploy runs (from step 1) against OrbStack. The owner's hand check on the VPS comes later, with their go-ahead.
- Keep it simple. Add no new service unless the choice in step 2 needs it.

## Ownership
May edit the paths in `owns`. Ask the coordinator before touching anything else.

## Acceptance
- [ ] Locally, Dokploy's deploy command (as found in step 1), then turning publishing on through the API, starts Postiz. A second deploy (redeploy) keeps the containers. Paste the log in the PR.
- [ ] After a fresh deploy, nothing from the publishing group is running until publishing is turned on (R5-8).
- [ ] A deploy test pins the chosen Compose shape.
- [ ] `make verify` is green.

## References
CO-160 #485 · architecture-web §8 · architecture-fleet R5-8
