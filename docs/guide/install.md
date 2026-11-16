# Installing Outreach on your computer

This guide is for anyone, including people who have never used a terminal. It takes about fifteen minutes, most of it waiting for downloads. You will paste a few lines into a terminal window; you never need to open or change a file.

Outreach runs in the background on your own Mac or Linux computer. Its screens open in your web browser at an address only your computer can reach.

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
The fleet is running. Open this link in your browser; it lets that browser into every screen:
http://127.0.0.1:7878/?key=…
To print the link again, run: sh scripts/fleet/open.sh
```

The link ends in a long private key, different on every computer. Keep it to yourself: whoever opens it can use your screens.

If it stops with a message instead, the message says what to do in one sentence. [If something does not start](#if-something-does-not-start) explains each one.

## 4. Open your link

Open the link it printed in your browser. `127.0.0.1` means "this computer": no other computer, not even one on your own network, can open it.

The browser keeps the key and goes straight to the main screen, so the address bar then shows just <http://127.0.0.1:7878>. From then on that address opens in the same browser without the link; you can bookmark it. Each bot also has its own screens at its own address, from `http://127.0.0.1:7801` for bot 1 to `http://127.0.0.1:7805` for bot 5. The main screen links to them, and they open with the same key.

### Open the screens again

A page that says it "opens only in the browser of the person who set up Outreach" means this browser does not have the key: it is a new browser, or its cookies were cleared. Open a terminal in the Outreach folder (step 2), paste this line, and open the link it prints:

```sh
sh scripts/fleet/open.sh
```

## 5. What the first run asks for

The first time the main screen opens it walks you through, one step at a time:

1. what Outreach does and the rules it always follows: every email carries a way to opt out, nobody on a do-not-contact list is ever written to, daily limits are never exceeded, and only the countries you allow are contacted;
2. choosing a starting point and describing the work you want clients for;
3. connecting a model: you paste a key from your model provider (OpenRouter is the default) and press **Test**;
4. connecting a way to send email, with its own **Test** button;
5. the strategy the bot proposes.

You type keys and passwords into these screens. They are stored inside that bot's own storage and never shown again; you can replace them, not read them back. You can skip any step and finish it later.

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

It rebuilds Outreach and restarts it. Your bots, their history and your settings are kept.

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

Docker keeps everything Outreach knows in six storage areas called volumes: `outreach_fleet-data` for the main screen, and `outreach_bot-1-data` to `outreach_bot-5-data`, one per bot. Each bot's leads, emails, history, keys and passwords are in its own volume and nowhere else. The folder itself holds two small things of its own: `.env` (your time zone and the private token the parts of Outreach use to recognise each other) and `secrets/`.

**To make a backup**, open a terminal in the folder and paste these three lines, one at a time. The first stops Outreach so nothing changes while it is copied; the second writes one file per volume into a new `backups` folder; the third starts Outreach again.

```sh
docker compose stop
mkdir -p backups && chmod 700 backups && for v in fleet-data bot-1-data bot-2-data bot-3-data bot-4-data bot-5-data; do docker run --rm -v outreach_$v:/data:ro -v "$PWD/backups:/backup" busybox:1.37.0 tar czf /backup/$v.tar.gz -C /data .; done
sh install.sh
```

Copy the `backups` folder, together with `.env` and `secrets/`, somewhere safe such as an external drive. The backup holds keys and passwords, so keep it private.

**To restore a backup**, put the `backups` folder (and `.env` and `secrets/`, if you kept them) back into the Outreach folder, then paste these lines one at a time. The first removes Outreach's containers; the second **replaces everything Outreach holds now** with the backup; the third starts it again. On a new computer, first get Docker (step 1) and run `sh install.sh` once.

```sh
sh install.sh --uninstall
for v in fleet-data bot-1-data bot-2-data bot-3-data bot-4-data bot-5-data; do docker volume create --label com.docker.compose.project=outreach --label com.docker.compose.volume=$v outreach_$v >/dev/null && docker run --rm -v outreach_$v:/data -v "$PWD/backups:/backup:ro" busybox:1.37.0 sh -c "find /data -mindepth 1 -delete && tar xzf /backup/$v.tar.gz -C /data && chown -R 65532:65532 /data"; done
sh install.sh
```

## If something does not start

- **"Docker is not installed"**: install it as in step 1, then run `sh install.sh` again.
- **"Docker Compose is missing" or "The Docker Compose plugin is missing"**: on a Mac, update Docker Desktop or OrbStack; on Linux, install the `docker-compose-plugin` package as the message says. Then run the line again.
- **"Docker is installed but not answering"**: on a Mac, open Docker Desktop or OrbStack and wait until it says it is running. On Linux, paste `sudo systemctl start docker`; if that does not help, you may not yet be allowed to use Docker, so paste the two `sudo` lines at the end of step 1 and log out and back in.
- **"permission denied" together with "docker.sock"** (Linux): the same fix, the two `sudo` lines at the end of step 1, then log out and back in.
- **"port is already allocated" or "address already in use"**: another program is using an address Outreach needs, often an older copy of Outreach. Quit it (if it is the older Outreach, follow the [move-in runbook](../runbooks/fleet-install.md)), then run the line again.
- **"The fleet did not start within three minutes"**: paste `docker compose logs fleet` and read the last lines; they name the problem. Restarting Docker and running `sh install.sh` again fixes most passing problems.
- **A download fails while building**: your internet connection dropped. Run the line again; it carries on where it stopped.
- **The page says it opens only in the browser of the person who set up Outreach**: follow [Open the screens again](#open-the-screens-again).
- **The page does not open**: check the address is exactly `http://127.0.0.1:7878` (with `http`, not `https`), and paste `docker compose ps` to see which parts are running. The main screen and each bot you created should say `Up`; empty bot slots say `Exited`, which is normal.
