# Move a version 1 bot into the fleet

For the owner of a version 1 bot installed with [install.md](install.md) (a launchd login agent on a Mac). After this, your bot is bot 1 of the fleet: same database, same history, same do-not-contact list, now running in Docker beside the fleet's main screen ([architecture-fleet §12](../architecture-fleet.md#12-upgrading-from-version-1)).

A first-time install with no version 1 bot only needs the [install guide](../guide/install.md).

The move copies; it never changes or deletes version 1's files. Until bot 1 has sent anything from the fleet you can go back (see [Going back](#going-back)).

## Before you start

- Docker is installed and running ([install guide, step 1](../guide/install.md#1-get-docker)).
- You know where version 1 keeps its data. The default is `~/Library/Application Support/Outreach`; if you set `OUTREACH_DATA_DIR`, it is that folder. It holds `outreach.db` and, usually, `secrets.env`.
- Run every command below from the repository folder, before installing the fleet there.

## 1. Stop version 1

```sh
~/bin/outreach service uninstall
~/bin/outreach service status
```

The second command must print `Not loaded.` The upgrade script refuses to run while the agent is loaded, because copying a database while it is being written can lose the latest changes.

## 2. See what the move will do

```sh
sh scripts/fleet/upgrade-from-v1.sh --dry-run
```

If your data is not in the default folder, add it at the end: `sh scripts/fleet/upgrade-from-v1.sh --dry-run "/path/to/data"`. It prints the copies it would make and changes nothing:

- every file in the data folder except `secrets.env` into the Docker volume `outreach_bot-1-data`, owned by the user the bots run as;
- `secrets.env` to `secrets/bot-1.env`, readable only by you, unless that file already has something in it.

## 3. Move it

```sh
sh scripts/fleet/upgrade-from-v1.sh
```

It refuses, and copies nothing, if version 1 is still loaded, if there is no `outreach.db` in the folder, or if bot 1's volume already holds a database (after a first move, or when the fleet was installed first). In the last case decide which copy you want: to start over from version 1, remove the fleet's copy with `sh install.sh --uninstall` and `docker volume rm outreach_bot-1-data`, then run the move again.

## 4. Start the fleet

```sh
sh install.sh
```

When it prints the link, open it in your browser: it ends in `?key=` and the fleet's owner key, and the browser keeps that key and goes on to <http://127.0.0.1:7878>. The fleet registers the running bot 1 under its own name and goal, and bot 1 sends its do-not-contact entries to the fleet's shared list. The fleet adopts bot 1 only when it is set up, that is when `secrets.env` held a model key or a mailbox address and password; otherwise it treats slot 1 as empty and stops it, and the first run on the main screen creates bot 1 instead. If that happens to your bot, check that step 3 copied `secrets.env` (the file `secrets/bot-1.env` is not empty), then run `sh install.sh` again. Bot 1's own dashboard is now at <http://127.0.0.1:7801>, which the fleet answers and passes to bot 1; the old address `http://127.0.0.1:7878` is the fleet's main screen. A browser without the key gets a page saying the screens open only in the owner's browser: run `sh scripts/fleet/open.sh` and open the link it prints.

To check that bot 1 opened your database, look for your leads and history on its dashboard, or read its log:

```sh
docker compose logs bot-1
```

It starts with an `outreach started` line showing `"data_dir":"/data"`. Errors are the lines with `"level":"ERROR"`.

## Each bot's token

`install.sh` gives each bot a private token of its own in `.env`: `OUTREACH_BOT_1_TOKEN` to `OUTREACH_BOT_5_TOKEN`. A bot proves with it that a call between it and the fleet comes from that bot. The fleet holds all five; each bot holds only its own, so a bot cannot act as another or change another bot's settings. Never copy one bot's token to another bot's line.

It also makes the owner keys: `OUTREACH_FLEET_OWNER_KEY`, which reaches your browser once through the printed link, and `OUTREACH_BOT_1_OWNER_KEY` to `OUTREACH_BOT_5_OWNER_KEY`, which only the fleet and that bot hold. Every screen, the fleet's and each bot's, opens only with the fleet's key in the browser. A bot publishes no port of its own: the fleet answers bot *n*'s address `127.0.0.1:780n` and passes the request on with that bot's key, so no bot ever sees your browser's key.

Running `sh install.sh` again keeps the tokens and keys already in `.env` and adds only missing ones. If you installed the fleet before it had owner keys, `docker compose up` stops with `.env has no OUTREACH_FLEET_OWNER_KEY` until you run `sh install.sh` once. If you installed the fleet before bots had tokens of their own, run `sh install.sh` once: it adds the five tokens and restarts every container with them. Until then, `docker compose up` stops with `.env has no OUTREACH_BOT_1_TOKEN`. The older `OUTREACH_FLEET_TOKEN` line in `.env` is no longer used; you can leave it or delete it.

## Social publishing

Social publishing is optional and starts turned off. `sh install.sh` downloads and creates the publishing containers (about 5.2 GB on disk) without starting them, so they use no memory until you turn publishing on from the fleet screen; re-running `sh install.sh` leaves their state and data untouched. To turn publishing on and connect social accounts, see [Publishing social posts](social-publishing.md).

## Reading logs

Each container writes one JSON object per line, and Docker keeps them. Version 1's log file under `logs/` in the old data folder is no longer written.

| To see | Run |
|---|---|
| Which containers run, and their health | `docker compose ps -a` |
| The fleet's log | `docker compose logs fleet` |
| One bot's log | `docker compose logs bot-1` (`bot-2` … `bot-5`) |
| Follow a log live (Ctrl-C to stop) | `docker compose logs -f bot-1` |
| Only the last hour | `docker compose logs --since 1h bot-1` |
| Only errors | `docker compose logs bot-1 \| grep '"level":"ERROR"'` |
| The Docker proxy's log | `docker compose logs docker-proxy` |

Empty bot slots show `Exited (0)`: the fleet stops them until a bot is created there.

## Going back

Version 1's folder is untouched, so you can return to it:

```sh
sh install.sh --uninstall
~/bin/outreach service install
```

Do this only before bot 1 has sent or received anything in the fleet. What it did there is in the volume `outreach_bot-1-data`, not in version 1's database, so going back afterwards would let version 1 write again to someone the fleet already contacted.
