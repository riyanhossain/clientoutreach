# Install outreach on your Mac

This sets outreach up to start by itself whenever you log in. It takes about five minutes. You need Go and this repository checked out.

## 1. Build

```bash
make build
```

This produces `bin/outreach`.

## 2. Put the binary somewhere stable

The login agent remembers the binary's full path, so move it out of the repository first. Otherwise a `git clean` or a moved checkout would break it.

```bash
mkdir -p ~/bin
cp bin/outreach ~/bin/outreach
```

Run every command below with this copy (`~/bin/outreach`), not with `bin/outreach`.

## 3. Create the secrets file

Your data lives in `~/Library/Application Support/Outreach`. The secrets file sits next to the database and must be readable only by you: outreach refuses to start if it is open to anyone else.

```bash
mkdir -p ~/Library/Application\ Support/Outreach
touch ~/Library/Application\ Support/Outreach/secrets.env
chmod 600 ~/Library/Application\ Support/Outreach/secrets.env
open -e ~/Library/Application\ Support/Outreach/secrets.env
```

Add one `KEY=value` line for each key you have. The file is optional: outreach starts without it, and model calls or email only fail when they are tried.

| Key | What it is |
|---|---|
| `OPENROUTER_API_KEY` | Your OpenRouter API key |
| `EMAIL_ADDRESS` | The alias the bot sends from and reads |
| `EMAIL_LOGIN` | The Gmail account that owns the alias |
| `EMAIL_APP_PASSWORD` | A Gmail app password for that account |
| `IMAP_ADDR` | Optional; defaults to `imap.gmail.com:993` |
| `SMTP_ADDR` | Optional; defaults to `smtp.gmail.com:587` |

Never put these values anywhere else, and never commit the file.

## 4. Install the login agent

```bash
~/bin/outreach service install
```

This writes `~/Library/LaunchAgents/com.clientoutreach.outreach.plist` and loads it, so `outreach serve` starts now and again at every login. If it stops, macOS starts it again. The plist holds only the binary's path and the data directory; your secrets stay in `secrets.env`.

To check it:

```bash
~/bin/outreach service status
```

It should say `Loaded and running.`

## 5. Open the dashboard

Go to <http://127.0.0.1:7878>. The System screen lists the Heartbeat job, which runs every minute; its "Last ran" time should keep moving.

The dashboard only listens on your own Mac, so nothing else on the network can reach it.

## Logs

Everything outreach writes goes to

```
~/Library/Application Support/Outreach/logs/outreach.log
```

as one JSON object per line. To watch it live:

```bash
tail -f ~/Library/Application\ Support/Outreach/logs/outreach.log
```

## Uninstall

```bash
~/bin/outreach service uninstall
```

This stops outreach and removes the login agent. Your data, secrets and logs stay in `~/Library/Application Support/Outreach`; delete that folder too if you want them gone.

## Updating to a new build

Uninstall, copy the new binary over the old one, then install again:

```bash
~/bin/outreach service uninstall
make build && cp bin/outreach ~/bin/outreach
~/bin/outreach service install
```

## If something goes wrong

- **`outreach is already running on data directory …`** in the log: another `outreach serve` is using the same data. Stop it, or run `service status` to see if the login agent is the one running.
- **`secrets file … is open to group or others`**: run `chmod 600` on the file as in step 3.
- **`Loaded, not running`**: outreach keeps failing to start. The reason is at the end of the log file.
- **`loading the agent …` during install**: the agent is already loaded. Run `service uninstall`, then `service install` again.
