# What runs, and reading its logs

To install, follow the [install guide](../guide/install.md). This page says what the install runs and how to read what it writes ([architecture-web §5](../architecture-web.md#5-what-runs-after-r8)).

## What runs

| Container | What it is |
|---|---|
| `outreach` | The one service: every agent, the JSON API and the web app, on <http://127.0.0.1:7878>, and the only way to the publisher, on <http://localhost:7809> (on a server, its own domain). Its data is in the Docker volume `outreach_outreach-data`: the registry of agents and the shared do-not-contact list in `outreach.db`, the owner account in `auth.db`, and one folder per agent under `agents/`. |
| `docker-proxy` | Lets `outreach` start and stop the browser and publishing containers, and nothing else. |
| `browser-1` … `browser-5` | One browser each, for social channels that have no public API. |
| `postiz` and its four services | Social publishing, off until you turn it on. |
| `caddy` | Only on a server installed with `sh install.sh --domain`: HTTPS on ports 80 and 443, for the app's domain and the publisher's, both passed to `outreach`. |

Agents run inside `outreach`; there is no container per agent. `outreach` may use up to 1 GB of memory. To change that, add a line such as `OUTREACH_MEMORY=2g` to `.env` and run `sh install.sh` again.

When the install finishes it prints a link that creates your owner account. It works once. To print a new one, or the address to sign in at once the account exists, run:

```sh
sh scripts/fleet/open.sh
```

## The keys in `.env`

`install.sh` writes `.env` once and, on a later run, only adds what is missing:

- `TZ`, your machine's time zone.
- `OUTREACH_BROWSER_1_KEY` to `OUTREACH_BROWSER_5_KEY`: each browser container's view key. Only `outreach` and that browser hold it, and your browser never does.
- `POSTIZ_JWT_SECRET`, `POSTIZ_DB_PASSWORD` and `TEMPORAL_DB_PASSWORD`, for the publishing services.
- On a server only, `OUTREACH_PUBLIC_URL` and `OUTREACH_POSTIZ_PUBLIC_URL`: the app's address and the publisher's, which `sh install.sh --domain` writes and replaces. While they are there, every run starts Caddy too.

If `docker compose up` stops with `.env has no OUTREACH_BROWSER_1_KEY` (or another name), run `sh install.sh` once: it adds the missing line. Lines an older install wrote for its bots (`OUTREACH_BOT_1_TOKEN`, `OUTREACH_FLEET_OWNER_KEY` and the like) are no longer used; you can leave them or delete them.

## Social publishing

Social publishing is optional and starts turned off. `sh install.sh` downloads and creates the publishing containers (about 5.2 GB on disk) without starting them, so they use no memory until you turn publishing on; running `sh install.sh` again leaves their state and data alone. To turn publishing on and connect social accounts, see [Publishing social posts](social-publishing.md).

## Browser environments

`browser-1` to `browser-5` each run Chromium on a virtual display inside their own container, with their own saved profile volume (`browser-1-data` to `browser-5-data`), on a private network shared only with `outreach`, and publish no port on your machine. Nothing appears on your desktop; when you connect an account, you sign in once by hand through the remote view.

Each running browser container uses about 220 to 350 MiB of memory during normal browsing (peaking around 510 MiB on heavy pages) and has a hard limit of 1 GB, including up to 256 MiB for its temporary `/tmp` scratch area. Each stays stopped until an environment uses its slot, so unused slots take no memory.

## Reading logs

Each container writes one JSON object per line, and Docker keeps them. Every line an agent writes carries `"agent":"ag_…"`, its ID.

| To see | Run |
|---|---|
| Which containers run, and their health | `docker compose ps -a` |
| The service's log, every agent included | `docker compose logs outreach` |
| One agent's lines | `docker compose logs outreach \| grep '"agent":"ag_7k2m9x4qpz3c"'` (with its ID) |
| One browser container's log | `docker compose logs browser-1` (`browser-2` … `browser-5`) |
| Follow the log live (Ctrl-C to stop) | `docker compose logs -f outreach` |
| Only the last hour | `docker compose logs --since 1h outreach` |
| Only errors | `docker compose logs outreach \| grep '"level":"ERROR"'` |
| The Docker proxy's log | `docker compose logs docker-proxy` |
| Caddy's log, on a server (certificates) | `docker compose logs caddy` |

Empty browser slots show `Exited (0)`: `outreach` stops them until an environment uses that slot.
