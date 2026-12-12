# Installing Outreach

This guide is for anyone, including people who have never used a terminal. It takes about fifteen minutes, most of it waiting for downloads. You will paste a few lines into a terminal window; you never need to open or change a file.

Outreach runs in the background on your own Mac or Linux computer, or on a server you rent. On a computer its screens open in your web browser at an address only that computer can reach; on a server, at your own domain over HTTPS, behind your sign-in. Steps 1 to 9 are for a computer. [On a server](#10-on-a-server) and [Behind Dokploy](#11-behind-dokploy-or-another-reverse-proxy) say what changes there.

## 1. Get Docker

Docker is free software that runs Outreach in sealed boxes called containers. You install it once.

**On a Mac** (Apple silicon or Intel), pick one:

- **Docker Desktop:** go to <https://docs.docker.com/desktop/setup/install/mac-install/>, download the version for your Mac's chip, open the downloaded file, drag Docker into Applications, then open Docker from Applications and accept its terms. Docker Desktop is free for personal use and small businesses; larger companies need a paid plan.
- **OrbStack:** go to <https://orbstack.dev>, download it, drag it into Applications and open it once.

**On Linux:** follow the page for your distribution at <https://docs.docker.com/engine/install/>. It installs Docker Engine and the Compose plugin. Then let your own user run Docker without typing `sudo` each time: paste these two lines one at a time, then log out and back in.

```sh
sudo groupadd docker
sudo usermod -aG docker $USER
```

(The first line may say the group already exists. That is fine.)

## 2. Open a terminal in the Outreach folder

You were given a folder called `clientoutreach` (or similar). Open a terminal window inside it:

- **Mac:** in Finder, right-click the folder, then choose **Services → New Terminal at Folder**. If you do not see that, open **Terminal** from Applications → Utilities, type `cd ` (with a space after it), drag the folder onto the Terminal window, and press Return.
- **Linux:** right-click the folder and choose **Open in Terminal**.

## 3. Run the one line

Paste this and press Return:

```sh
sh install.sh
```

It checks that Docker is there, creates your private settings, builds Outreach for your computer and starts it. The first run downloads a few hundred megabytes and can take several minutes. When it is done it says:

```
Outreach is running.
Open this link in your browser to create the owner account. It works once.
http://127.0.0.1:7878/setup?code=…
To print this again, run: sh scripts/fleet/open.sh
```

The link ends in a long one-time code. Whoever opens it first creates the account, so open it yourself, straight away.

If it stops with a message instead, the message says what to do in one sentence. [If something does not start](#if-something-does-not-start) explains each one.

**Your company domain.** If your company has its own email domain, say `example.com`, name it once, so Outreach never sends cold email from it or from any name under it:

```sh
sh install.sh --company-domain example.com
```

You can add it to any run of the line, and later runs keep it. Run it with `--company-domain` again only to change the name. The agent's **Settings → Connections** screen shows the name the install was given, and refuses a mailbox at that domain.

**Web search needs no step.** The line also starts a small search service, SearXNG, that agents use to check a lead is a real business. It may use up to about 512 MB of memory. It asks only two search engines, DuckDuckGo and Brave, and identifies itself as SearXNG does by default. Those engines do not allow automated searches, so they may block it; then lead checks carry on without search.

## 4. Create your account and sign in

Open the link it printed. `127.0.0.1` means "this computer": no other computer, not even one on your own network, can open it.

The **Setup** page asks for an email address and a password of 12 to 256 characters. That is the one owner account; there are no others. Outreach never sends email to that address: it is only your sign-in name. You are signed in as soon as you press the button.

From then on, open <http://127.0.0.1:7878> and sign in with that email and password. You can bookmark it. A browser stays signed in for 30 days.

- **Print the link again:** open a terminal in the Outreach folder (step 2) and run `sh scripts/fleet/open.sh`. Before the account exists it prints a new setup link, and the old one stops working; afterwards it prints the address to sign in at.
- **Forgot the password:** open a terminal in the folder and run `docker compose exec -it outreach outreach reset-password`. It asks for the new password twice and signs every browser out.

## 5. Set up your first agent

An agent is one search for clients: its own work description, leads, emails, model key and limits. You can run up to five, side by side. The first time you sign in, Outreach walks you through your first one, a step at a time:

1. what Outreach does and the rules it always follows: every email carries a way to opt out, nobody on a do-not-contact list is ever written to, daily limits are never exceeded, and only the countries you allow are contacted;
2. choosing a starting point and describing the work you want clients for;
3. connecting a model: you paste a key from your model provider (OpenRouter is the default) and press **Test**;
4. connecting a way to send email, with its own **Test** button;
5. the strategy the agent proposes.

You type keys and passwords into these screens. Each is stored with that agent only and never shown again; you can replace it, not read it back. You can skip any step and finish it later. The agent switcher at the top of the sidebar moves between **All agents** and each one.

## 6. Start it with your computer

Outreach restarts by itself whenever Docker starts, so you only need Docker to start when your computer does.

- **Docker Desktop:** open Docker Desktop, go to **Settings → General** and turn on **Start Docker Desktop when you sign in to your computer**.
- **OrbStack:** open OrbStack's **Settings** and turn on starting it at login.
- **Linux:** paste these two lines once:

  ```sh
  sudo systemctl enable docker.service
  sudo systemctl enable containerd.service
  ```

Sleep is fine. When your computer wakes, each schedule runs once and sending continues at its normal pace.

## 7. Upgrading

When you receive a newer copy of the folder, open a terminal in it (step 2) and run the same line again:

```sh
sh install.sh
```

It rebuilds Outreach and restarts it. Your account, your agents, their history and your settings are kept.

## 8. Stopping

To stop everything for now, open a terminal in the folder and paste:

```sh
docker compose stop
```

To start again, run `sh install.sh`.

To remove Outreach's containers completely, paste:

```sh
sh install.sh --uninstall
```

This keeps your data and prints where it is. Running `sh install.sh` later brings everything back as it was.

## 9. Where your data lives, and backups

Docker keeps everything Outreach knows in storage areas called volumes. `outreach_outreach-data` holds your account, every agent's leads, emails, history, keys and passwords. `outreach_browser-1-data` to `outreach_browser-5-data` hold the browsers' saved sign-ins. The publishing volumes (`outreach_postiz-…` and `outreach_temporal-…`) hold the publisher's own data, if you use it. The folder itself holds one small file of its own, `.env`: your time zone and the private keys the parts of Outreach use to recognise each other.

**To make a backup**, open a terminal in the folder and paste these three lines, one at a time. The first stops Outreach so nothing changes while it is copied; the second writes one file per volume into a new `backups` folder; the third starts Outreach again.

```sh
docker compose stop
mkdir -p backups && chmod 700 backups && for v in outreach-data browser-1-data browser-2-data browser-3-data browser-4-data browser-5-data; do docker run --rm -v outreach_$v:/data:ro -v "$PWD/backups:/backup" busybox:1.37.0 tar czf /backup/$v.tar.gz -C /data .; done
sh install.sh
```

Copy the `backups` folder, together with `.env`, somewhere safe such as an external drive. The backup holds keys and passwords, so keep it private.

**To restore a backup**, put the `backups` folder (and `.env`, if you kept it) back into the Outreach folder, then paste these lines one at a time. The first removes Outreach's containers; the second **replaces everything Outreach holds now** with the backup; the third starts it again. On a new computer, first get Docker (step 1) and run `sh install.sh` once.

```sh
sh install.sh --uninstall
for v in outreach-data browser-1-data browser-2-data browser-3-data browser-4-data browser-5-data; do docker volume create --label com.docker.compose.project=outreach --label com.docker.compose.volume=$v outreach_$v >/dev/null && docker run --rm -v outreach_$v:/data -v "$PWD/backups:/backup:ro" busybox:1.37.0 sh -c "find /data -mindepth 1 -delete && tar xzf /backup/$v.tar.gz -C /data && chown -R 65532:65532 /data"; done
sh install.sh
```

**Copies Outreach makes by itself.** Every night Outreach copies each agent's data, your account and its own list of agents, keeping the last 7 copies, and writes the do-not-contact list to a file. Before an upgrade changes how its data is stored, it makes one more copy. These copies stay inside `outreach_outreach-data`, so a backup made as above includes them. They protect against a bad upgrade or a damaged file, not against losing the computer or the server. The agent's **System** screen shows when `system.backup` last ran, and **All agents → Account** has **Download the do-not-contact list**.

### On a server, or behind Dokploy

The same backup works on a server, with two changes: the names of the storage areas, and how you stop and start Outreach. Do it in a terminal connected to the server (`ssh root@192.0.2.10`, with your server's address).

1. **Find the prefix.** Paste this line:

   ```sh
   docker volume ls --format '{{.Name}}' | grep 'outreach-data$'
   ```

   It prints one name, such as `outreach_outreach-data` after `sh install.sh`, or the Dokploy app's own name followed by `_outreach-data`. The part before `_outreach-data` is the prefix. In the lines below, put it in place of `PREFIX`.
2. **Stop Outreach.** After `sh install.sh`, run `docker compose stop` in the Outreach folder. Behind Dokploy, stop the app on its **General** page.
3. **Make the backup:**

   ```sh
   p=PREFIX; mkdir -p "$HOME/outreach-backups" && chmod 700 "$HOME/outreach-backups" && for v in outreach-data browser-1-data browser-2-data browser-3-data browser-4-data browser-5-data; do docker run --rm -v ${p}_$v:/data:ro -v "$HOME/outreach-backups:/backup" busybox:1.37.0 tar czf /backup/$v.tar.gz -C /data .; done
   ```

4. **Start Outreach again:** `sh install.sh` in the Outreach folder, or **Deploy** in Dokploy.
5. **Copy it to your own computer.** In a terminal on your computer, paste:

   ```sh
   scp -r root@192.0.2.10:outreach-backups ./outreach-backups
   ```

   Keep it somewhere safe, with a copy of `.env` from the server's Outreach folder, or of the app's **Environment** in Dokploy. It holds keys and passwords, so keep it private.

**To restore it on a server**, copy the folder back with `scp -r ./outreach-backups root@192.0.2.10:` from your computer, find the prefix and stop Outreach (steps 1 and 2 above), then paste this line on the server. It **replaces everything Outreach holds now** with the backup. On a new server, install and start Outreach once first, so its storage areas exist.

```sh
p=PREFIX; for v in outreach-data browser-1-data browser-2-data browser-3-data browser-4-data browser-5-data; do docker run --rm -v ${p}_$v:/data -v "$HOME/outreach-backups:/backup:ro" busybox:1.37.0 sh -c "find /data -mindepth 1 -delete && tar xzf /backup/$v.tar.gz -C /data && chown -R 65532:65532 /data"; done
```

Then start Outreach again (step 4).

## 10. On a server

Outreach can run on a Linux server you rent, so it works while your computer is off and you can open it from anywhere. The server needs Docker (step 1, the Linux part) and nothing else listening on ports 80 and 443. Outreach puts a small web server called Caddy in front of itself, which gets and renews free HTTPS certificates from Let's Encrypt by itself.

You need two names under a domain you own. Say your domain is `example.com`: Outreach answers at `outreach.example.com`, and the publisher at `outreach-postiz.example.com`. The publisher needs its own name so that its sign-in stays apart from Outreach's.

1. **Point both names at the server.** At the company that runs your domain's DNS (often where you bought the domain), add two `A` records: `outreach` and `outreach-postiz`, each with your server's IP address (IPv4). If the server has an IPv6 address, add two `AAAA` records the same way. On Cloudflare, set each record to **DNS only** (the grey cloud), so the certificate requests reach the server. Wait until `ping outreach.example.com` on your computer answers from the server's address; that can take from a minute to an hour.
2. **Copy the Outreach folder to the server** and open a terminal in it there, for example over `ssh`.
3. **Run the one line with your name:**

   ```sh
   sh install.sh --domain outreach.example.com --company-domain example.com
   ```

   `--company-domain` names your company's own email domain, as in [step 3](#3-run-the-one-line); leave it out if you have none. To give the publisher another name, add `--postiz-domain social.example.com` (and point that name at the server too).

It prints a setup link such as `https://outreach.example.com/setup?code=…`. Open it in your browser and create the account as in step 4. From then on, sign in at `https://outreach.example.com`.

The domain is kept in `.env`, so upgrading is the same `sh install.sh`, without `--domain`. Run it with `--domain` again only to change the name.

**To try it on your own computer first**, run `sh install.sh --domain outreach.localhost`. Names ending in `.localhost` always mean "this computer", and Caddy uses its own local certificate for them instead of Let's Encrypt. Your browser will warn that it does not know that certificate; that is expected here, and only here.

## 11. Behind Dokploy, or another reverse proxy

If the server already runs a web server that holds ports 80 and 443, as Dokploy does with its Traefik, let it handle HTTPS instead: do not use `--domain`. Outreach needs two routes from it, whatever it is:

- the app's domain to `outreach:7878`;
- the publisher's domain to `outreach:7809`. Outreach itself lets only you through there, after you sign in, so the proxy needs no sign-in rule of its own.

The DNS records are the same as in step 1 of [On a server](#10-on-a-server), and on Cloudflare they stay **DNS only**, so the proxy can get the certificates.

**On Dokploy:**

1. **Create the app.** In your project, choose **Create Service → Compose**, type **Docker Compose**. Under **General**, pick your copy of the Outreach Git repository and its branch, with the compose path `./docker-compose.yml`, and save.
2. **Set its environment.** Under **Environment**, paste these lines with your own values. Dokploy saves them in a `.env` file beside the Compose file, which Compose reads. Make each `…` a new random value: run `openssl rand -hex 32` once per line on any computer. Keep a copy; a changed database password locks the publisher out of its own data.

   ```
   TZ=Europe/London
   OUTREACH_PUBLIC_URL=https://outreach.example.com
   OUTREACH_POSTIZ_PUBLIC_URL=https://outreach-postiz.example.com
   OUTREACH_BROWSER_1_KEY=…
   OUTREACH_BROWSER_2_KEY=…
   OUTREACH_BROWSER_3_KEY=…
   OUTREACH_BROWSER_4_KEY=…
   OUTREACH_BROWSER_5_KEY=…
   POSTIZ_JWT_SECRET=…
   POSTIZ_DB_PASSWORD=…
   TEMPORAL_DB_PASSWORD=…
   OUTREACH_COMPANY_DOMAIN=example.com
   ```

   `OUTREACH_COMPANY_DOMAIN` is your company's own email domain, which Outreach never sends from ([step 3](#3-run-the-one-line)); leave the line out if you have none. The search service needs no line of its own.

3. **Add the two domains.** Under **Domains**, add `outreach.example.com` for the service `outreach`, path `/`, container port `7878`, **HTTPS** on, certificate **Let's Encrypt**. Then add `outreach-postiz.example.com` the same way, for the same service `outreach`, with container port `7809`. Dokploy writes Traefik's routes itself; **Preview Compose** shows them.
4. **Set the deploy command.** Under **Advanced → Run Command**, paste this line into **Command** and save:

   ```
   compose up -d --build --remove-orphans && docker compose --profile publishing create --no-recreate postiz-postgres postiz-redis temporal-postgresql temporal postiz
   ```

   The first half is what Dokploy runs anyway. The second half, the same step `sh install.sh` takes on a computer, gets the social publisher ready without starting it: publishing stays off until you turn it on in Outreach.
5. **Deploy.** When `outreach` is running, open its **Logs** and find the line `No owner account yet. Open the setup link to create it.`, whose `setup_link` is your link. Open it and create the account as in [step 4](#4-create-your-account-and-sign-in).

Dokploy starts the stack without the `server` profile, so Caddy stays off and Traefik does its job. To upgrade, deploy again from Dokploy; the publisher keeps its data, and stays on or off as you left it. To make a backup or restore one, see [On a server, or behind Dokploy](#on-a-server-or-behind-dokploy) in step 9.

## If something does not start

- **"Docker is not installed"**: install it as in step 1, then run `sh install.sh` again.
- **"Docker Compose is missing" or "The Docker Compose plugin is missing"**: on a Mac, update Docker Desktop or OrbStack; on Linux, install the `docker-compose-plugin` package as the message says. Then run the line again.
- **"Docker is installed but not answering"**: on a Mac, open Docker Desktop or OrbStack and wait until it says it is running. On Linux, paste `sudo systemctl start docker`; if that does not help, you may not yet be allowed to use Docker, so paste the two `sudo` lines at the end of step 1 and log out and back in.
- **"permission denied" together with "docker.sock"** (Linux): the same fix, the two `sudo` lines at the end of step 1, then log out and back in.
- **"port is already allocated" or "address already in use"**: another program is using an address Outreach needs (7878 or 7809 on a computer; 80 or 443 on a server), often an older copy of Outreach or another web server. Quit it, then run the line again.
- **"Outreach did not start within three minutes"**: paste `docker compose logs outreach` and read the last lines; they name the problem. Restarting Docker and running `sh install.sh` again fixes most passing problems.
- **A download fails while building**: your internet connection dropped. Run the line again; it carries on where it stopped.
- **The setup link says it is no longer valid**: someone already created the account, or a newer link replaced it. Run `sh scripts/fleet/open.sh`: it prints a new link, or the address to sign in at.
- **The page does not open**: on a computer, check the address is exactly `http://127.0.0.1:7878` (with `http`, not `https`). Paste `docker compose ps` to see which parts are running: `outreach` should say `Up`; browsers no environment uses say `Exited`, which is normal.
- **On a server, the browser says the connection is not private**: Caddy could not get a certificate yet. Check that both names point at the server (step 1 of [On a server](#10-on-a-server)), that ports 80 and 443 are open in the server's firewall, and that Cloudflare shows **DNS only**. Then paste `docker compose logs caddy`; it retries by itself.
