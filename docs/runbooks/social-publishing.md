# Publishing social posts

This runbook explains how Outreach publishes short social posts for your agents, what it costs on your computer and on each social network, and how to turn it on, connect accounts, approve weekly batches, recover a stopped network, and turn it off ([PRD-v2 §11.1](../PRD-v2.md#111-publishing), [architecture-fleet §15](../architecture-fleet.md#15-r5-social-publishing)).

Everything below happens in your web browser. Once Outreach is installed, **you never edit a file and never type a terminal command**.

**No part of Outreach, and no agent or worker that builds or runs it, ever signs in to your social accounts.** You sign in to your own accounts yourself in your browser, inside the private publisher screen on your computer. Every address, handle, domain, and password label in this guide (`you+studio@example.com`, `studio.example.com`, `@example@mastodon.example.com`, `https://mastodon.example.com`) is a placeholder; use your own.

Every fact about **the publisher (Postiz)** and each social network in this guide was checked against official documentation, source repositories, and an isolated container measurement on **1 December 2026**, and cites its source in square brackets (`[S1]`–`[S23]`); see [Sources](#sources) at the end.

---

## 1. What publishing is, and what it costs

### Broadcast posts only

Social publishing in Outreach sends **short public posts** from an agent's own social accounts:

- **No recipient and no mentions:** a post is a broadcast. Outreach refuses any post that mentions or tags an account (`@example` or `@example@mastodon.example.com`), and never sends replies or direct messages through the publisher.
- **Always approved by you:** Outreach drafts a week of posts from your agent's saved identity and waits for your approval. Campaign trust and auto-approve never apply to posts.
- **Optional and off by default:** installing Outreach downloads and creates the publisher's containers without starting them. Until you turn publishing on, Outreach uses **0 MB of extra memory** and your email and lead-finding agents work as before.

### Memory and disk on your computer

Outreach runs **Postiz** (`v2.26.0`), an open-source social media publisher licensed under AGPL-3.0, privately on your computer alongside its own databases, cache, and workflow engine [S1, S2, S4]. Self-hosted Postiz includes every workspace, channel, and API feature at no software cost, with no paid tier or cloud account [S2, S5, S6].

Because Postiz brings its own background services (five containers in total, with Elasticsearch omitted because Temporal uses PostgreSQL directly [S8, S9, S12]), it is the heaviest optional part of Outreach:

| Resource | Cost on your computer |
|---|---|
| **Disk (always, once installed)** | About **5.2 GB** (`4.88 GiB`) on disk for the unpacked container images (about **1.9 GB** compressed to download), plus about **130 MB** (`118 MiB`) of database and configuration files once initialized with five workspaces and before any media uploads [S3, S12]. |
| **Memory while publishing is off** | **0 MB** — all five publishing services are stopped [S12]. |
| **Memory while publishing is on (idle, 5 workspaces, nothing posting)** | About **1.6 GiB** (`1.7 GB`, or ~`1,623 MiB`) across the five publishing services: the publisher (Postiz) uses about **1.25 GiB**, the workflow engine (Temporal) about **206 MiB**, the two PostgreSQL databases about **129 MiB** combined, and the Redis cache about **9 MiB** [S12]. Plan for **2 GB to 4 GB of free RAM** on your Mac or Linux computer while publishing is turned on [S4, S12]. |

### Networks at a glance

Not every social network is free or open to personal accounts in practice. These are each platform's own rules, so choosing which networks to connect is your decision:

| Network | In Outreach | Free? | Business account, Page, or app review needed? |
|---|---|---|---|
| **Bluesky** | Offered | **Free** ($0) [S10, S16] | **None.** Works with a normal personal or brand Bluesky account using an **App Password**; no business account, no Page, no developer app, and no app review [S10, S16]. |
| **Mastodon** | Offered | **Free** ($0) [S11, S17] | **None.** Works with a normal Mastodon account; no business account, no Page, and no app review [S11, S17]. Outreach registers the OAuth app on your chosen server automatically (one Mastodon server per Outreach installation), and you must tick **This is an automated account** on the profile [S11, S18]. |
| **LinkedIn (personal profile)** | Optional | **Free in money** ($0 API fee) [S13, S19] | **Needs a LinkedIn Page and LinkedIn approval (review).** Posts go to your personal profile (no paid LinkedIn account needed), **but** creating the required LinkedIn developer app requires associating and verifying a **LinkedIn Page** (Company Page), and Postiz requires LinkedIn's **Advertising API** product, which LinkedIn grants only after reviewing an access request form [S2, S13, S19, S20]. |
| **Facebook, Instagram, Threads (Meta)** | Not offered | Free in API fees ($0) [S14, S21] | **Needs a Page or professional account, Business Verification, and Meta App Review.** Publishing publicly in Live mode requires a Meta developer app, **Meta Business Verification**, and **Meta App Review** [S14, S21]. In addition, **Facebook** allows API posting **only to a Facebook Page** (never a personal profile), and **Instagram** requires an **Instagram Professional (Business or Creator) account** [S14, S21]. |
| **X (Twitter)** | Not offered | **Paid per post** [S23] | **Paid developer credits required.** X retired its free posting tier for new developer apps in favour of pay-per-use credits: creating a plain-text post costs **$0.015** and creating a post containing a link costs **$0.200** (plus an X developer app) [S15, S23]. No Page or business verification is required, but every post charges your X credit balance [S23]. |

---

## 2. Turn publishing on

1. Sign in to Outreach, choose **All agents** in the agent switcher at the top of the sidebar, and click **Publishing**.
2. Click **Turn on**.
3. Outreach starts the publisher's databases and cache first, then its workflow engine, and finally the publisher itself. On the very first start, wait up to a minute while the publisher sets up its database tables.
4. When the **Publishing** card shows **On**, the service table displays all five publishing services as **Running** with their live CPU and memory use.

---

## 3. Create your publisher account and one workspace per agent

Each agent that publishes must have **its own workspace** (which Postiz calls an **organisation**) with **its own API key**, so one agent can never see or post to another agent's social accounts [S2, S7].

Postiz creates a new workspace each time you register on its sign-up form [S2, S7]. Because the publisher runs privately behind your Outreach sign-in (at `http://localhost:7809` on a computer, or its own domain on a server) with no email service attached, accounts become active immediately without sending any confirmation email [S2, S5, S12].

1. On Outreach's **Publishing** screen, click **Open the publisher**. The publisher opens at its own address, already signed in: `http://localhost:7809/` on a computer, or the publisher's domain on a server (such as `https://outreach-postiz.example.com/`).
   - **Always start from that button.** The publisher answers only at its own address: `127.0.0.1:7809` is refused, and so is a browser that has not clicked the button since it last closed.
2. On the publisher's **Sign Up** screen, create the workspace for your first agent [S2, S7]:
   - **Email:** a label address for this agent, such as `you+studio@example.com` (nothing is emailed to it [S5, S12]).
   - **Password:** a strong password saved in your password manager.
   - **Company:** a clear workspace name matching the agent, such as `Studio`.
   - Click **Create Account** (if prompted to sign in, enter that email and password).
3. If a second agent will also publish, create a separate workspace for it [S2, S7]:
   - Sign out of the publisher (or finish connecting the first agent's channels in sections 4–7 first, then sign out).
   - Click **Sign Up** on the publisher's sign-in screen and register `you+product@example.com` with **Company** `Product`. Repeat (`you+consulting@example.com`, and so on) for each agent that will publish, up to five.
   - Do **not** use Postiz's *Customer* grouping inside a single workspace to separate agents — customer groups inside one workspace share one API key [S2, S7].
4. **Optional — switch between all agent workspaces from your first login:** if you prefer managing every agent's workspace from `you+studio@example.com` without signing out and in [S7]:
   - While signed in to the second agent's workspace (`you+product@example.com`), click **Settings** (the gear icon in the left rail) and open the **Teams** tab [S6, S7].
   - Click **Add another member**, select the **Admin** role, **untick** *Send invitation via email?*, and click **Copy Link** [S7].
   - Sign out, sign back in as `you+studio@example.com`, and open that copied link in the same browser.
   - An **organisation switcher** now appears in the publisher's top bar whenever your login belongs to more than one workspace; use it at any time to switch to the right agent's workspace before adding channels or copying an API key [S7].

---

## 4. Connect Bluesky (app password)

Bluesky is **free**, needs **no developer app, no Page, no business account, and no app review**, and connects directly inside the publisher with an **App Password** [S10, S16]. Nothing needs to be configured on Outreach's **Publishing** screen first.

1. In a browser tab, sign in to the Bluesky account this agent should use at `https://bsky.app`, and open **Settings → Privacy and Security → App Passwords** (`https://bsky.app/settings/app-passwords`) [S16].
2. Create a new app password (for example named `Outreach Studio`). Leave **Allow access to your direct messages** unticked — Outreach only publishes public posts here [S16]. Copy the generated `xxxx-xxxx-xxxx-xxxx` password right away; Bluesky shows it only once [S16].
   - *Note on two-factor sign-in:* Postiz's Bluesky connector does not prompt for email two-factor login codes [S2]; if Bluesky refuses the login with an authentication challenge, turn off email two-factor verification on that Bluesky account before connecting the app password.
3. Return to **the publisher** (`http://localhost:7809/`) and check the top bar to confirm you are inside **the right agent's workspace** [S7].
4. Click the **Calendar** icon in the left rail, click **Add Channel** in the left sidebar, and choose **Bluesky** [S7, S10].
5. Fill in the three fields [S2, S10]:
   - **Service:** keep `https://bsky.social` (unless your account lives on your own Bluesky Personal Data Server).
   - **Identifier:** your Bluesky handle without `@`, such as `studio.example.com`.
   - **Password:** paste the `xxxx-xxxx-xxxx-xxxx` **App Password** (never your main Bluesky password).
6. Submit the form. The Bluesky account appears under **Channels** in that workspace's sidebar. Keep **only one** Bluesky account in each agent's workspace.

---

## 5. Set up and connect Mastodon

Mastodon is **free** and needs **no business account, no Page, and no app review** [S11, S17].

**One Mastodon server for the whole installation:** Postiz's Mastodon connector takes a single server address across the publisher [S2, S11]. Every agent on this computer that posts to Mastodon must therefore use an account on **that same Mastodon server** (for example `https://mastodon.example.com`), while each agent still connects its own separate Mastodon account inside its own workspace.

### 5.1 Tick the server's automated-account box

Mastodon servers expect accounts that publish automatically to mark themselves as automated, and forbid unsolicited mentions or spam [S18]:

1. Sign in to the agent's Mastodon account on your chosen Mastodon server in your browser.
2. Check the server's **About** page to make sure automated posting is permitted under its local rules.
3. Open **Preferences → Profile → Appearance** (or **Edit profile**), tick **This is an automated account** (which shows Mastodon's automated `agent` badge on the profile [S18]), and click **Save changes**.

### 5.2 Save the Mastodon server on Outreach's Publishing screen

You do this once for all your agents (unless you later move all of your agents to a different Mastodon server):

1. Open Outreach's **Publishing** screen (under **All agents**).
2. In the **Mastodon** section, type your server's public `https://` address — such as `https://mastodon.example.com`, with no path at the end — into **Mastodon server address**, and click **Save Mastodon server**.
3. Outreach registers an OAuth app on that Mastodon server automatically, stores the generated app secret write-only (never displayed on screen), and restarts the publisher so Mastodon is ready [S11, S17].

The callback uses Outreach's `OUTREACH_POSTIZ_PUBLIC_URL` address (on a computer, its default is `http://localhost:7809`). If you registered Mastodon on a computer and later move Outreach to a server, the app you registered still has its `localhost` callback. Return to this screen and click **Save Mastodon server** again to register a new app with the server's public callback address.

### 5.3 Sign in from the agent's workspace

1. On Outreach's **Publishing** screen, click **Open the publisher** and switch to **the agent's workspace** [S7].
2. On the **Calendar** screen, click **Add Channel** in the left sidebar and choose **Mastodon** (choose **Mastodon**, not *M. Instance*, so Outreach recognises the network) [S2, S7].
3. Your browser goes to your Mastodon server. Sign in to **that agent's** Mastodon account (such as `@example@mastodon.example.com`) and click **Authorize** [S11].
4. Mastodon redirects your browser back to the publisher's `/integrations/social/mastodon`, Outreach passes the return redirect to the publisher, and the Mastodon account appears under **Channels** in that workspace [S2, S11]. Keep **only one** Mastodon account in each agent's workspace.

---

## 6. Optional: set up and connect LinkedIn

LinkedIn personal posting is **optional**. LinkedIn charges **$0** in API fees and posts go to a **personal LinkedIn profile**, **not** a company feed — **but** connecting LinkedIn through Postiz has three requirements you should weigh first [S2, S13, S19, S20]:

1. **A LinkedIn Page is required:** LinkedIn requires every developer app to be tied to and verified by a **LinkedIn Page** (Company Page), even when you only publish to your own personal profile [S19].
2. **LinkedIn Advertising API approval (review) is required:** besides **Share on LinkedIn** and **Sign In with LinkedIn using OpenID Connect**, Postiz checks for four organisation scopes (`r_basicprofile`, `rw_organization_admin`, `w_organization_social`, `r_organization_social`) and programmatic refresh tokens granted **only** by LinkedIn's **Advertising API** product [S2, S13, S20]. Until you submit LinkedIn's Advertising API access request form and LinkedIn approves it, Postiz rejects LinkedIn sign-in with a `NotEnoughScopes` error [S2, S13].
3. **Your own LinkedIn developer app is required:** you create the app once in LinkedIn's Developer Portal and paste its client ID and client secret into Outreach.

If you prefer not to set up LinkedIn, skip this section — Bluesky and Mastodon work without it. If you choose to connect LinkedIn:

1. Open the [LinkedIn Developer Portal](https://www.linkedin.com/developers/apps) in your browser, click **Create app**, enter an app name, attach your **LinkedIn Page** (such as `https://www.linkedin.com/company/example`), and upload an app logo [S13, S19].
2. Open the app's **Settings** tab, click **Verify** next to your LinkedIn Page, open the verification link as a super-admin of that Page, and approve it [S13, S19].
3. Open the **Products** tab and request all three products [S13]:
   - **Share on LinkedIn**
   - **Sign In with LinkedIn using OpenID Connect**
   - **Advertising API** — complete LinkedIn's access request form and wait until LinkedIn approves it before continuing [S13].
4. Once all three products show as active, open the **Auth** tab and check two items [S13, S20]:
   - Under **OAuth 2.0 scopes**, confirm all seven scopes are listed: `openid`, `profile`, `w_member_social`, `r_basicprofile`, `rw_organization_admin`, `w_organization_social`, and `r_organization_social` [S2, S13].
   - Under **Authorized redirect URLs for your app**, add this exact address (character for character, with `http://`, `localhost:7809`, and no `/` at the end — LinkedIn allows plain `http://` on `localhost` for local apps [S20]):
     `http://localhost:7809/integrations/social/linkedin`
     On a server, use the publisher's domain instead, such as `https://outreach-postiz.example.com/integrations/social/linkedin`.
5. Still on the **Auth** tab, copy the **Client ID** and **Primary Client Secret** [S13].
6. Open Outreach's **Publishing** screen (under **All agents**), paste them into **Client ID** and **Client secret** under **LinkedIn**, and click **Save LinkedIn app**. Both values are stored write-only (never shown again), your Mastodon setup is kept untouched, and Outreach restarts the publisher.
7. Click **Open the publisher**, switch to **the agent's workspace**, click **Add Channel** on the **Calendar** sidebar, choose **LinkedIn** (not *LinkedIn Page*), sign in to LinkedIn, and approve access [S7, S13]. Keep **only one** LinkedIn account in each agent's workspace.

---

## 7. Copy each workspace's key into its agent and choose its networks

Once an agent's workspace has its social accounts connected in the publisher, link that workspace to its agent in Outreach:

1. In **the publisher**, check the top bar to confirm you are viewing **the first agent's workspace** [S7].
2. Click **Settings** (the gear icon in the left rail), open the **Developers** tab, click the reveal icon beside **Public API**, and copy the workspace's API key [S6].
3. In Outreach, choose that agent in the agent switcher at the top of the sidebar, click **Settings**, and open the **Connections** tab.
4. Scroll to the **Publishing** section:
   - Paste the copied key into **Publisher key** and click **Test**. Outreach checks the key against the publisher and lists the connected accounts found in **that workspace only** [S2, S6, S12]. Once saved, the key is write-only (showing only **Set on …** and **Replace**, never the key itself).
   - Set **Posts per week** from `0` to `14` (the default is `3`; `0` turns weekly drafting off). Built-in daily guardrails always cap each agent at **2 posts a day on Bluesky**, **2 a day on Mastodon**, and **1 a day on LinkedIn**, spaced at least 90 seconds apart and sent only inside your agent's working hours.
   - Under **Accounts found, and which networks this agent posts to**, switch on the networks this agent should publish to (**Bluesky**, **Mastodon**, **LinkedIn**). A network can be switched on only when **Test** finds **one** active connected account for it in that workspace; if none or two accounts are connected, the row stays unavailable and explains what to change in the publisher.
   - Click **Save**.
5. **Turn on each network.** A network you switched on above doesn't post yet: like email, each starts off until you turn it on. In that agent's screens, open **Channels**. Each chosen network's row says **Connected in the publisher. Turn on when ready to publish.** Click **Turn on** on each row. From then on, approved posts go out on that network inside working hours. A network that later stops shows **Resume** instead (section 9).
6. Repeat steps 1–5 for every other agent that will publish, switching to its workspace in the publisher and pasting that workspace's key on that agent's **Settings → Connections** screen. Never reuse one workspace's key across two agents.

> **Character limits across networks:** every post an agent drafts goes out to **all** of that agent's chosen networks, so Outreach keeps every post within the shortest character limit among the networks you switched on (`300` characters on Bluesky, `500` on Mastodon, `3,000` on LinkedIn [S2]).

---

## 8. Approve the week on Posts

Outreach drafts posts in weekly batches so you can review the whole week in one sitting:

1. **Weekly drafting:** once a day, if your agent has at least one publishing network switched on and **Posts per week** above `0`, Outreach drafts the current week's posts (when at least two working days remain in the week) and drafts next week's batch starting three days before Monday. Every post is written strictly from your agent's saved **Identity** — if the writer lacked a detail, it flags a **Missing fact** rather than inventing anything.
2. **Where waiting posts appear:** the **Needs you** count under **All agents** and the agent's **Approvals** screen show how many post drafts are waiting, with a link to **Posts**.
3. **Reviewing on Posts:** click **Posts** in the agent's sidebar. Under **Waiting**, each draft shows:
   - the working day and time it is scheduled for;
   - the networks it will go to and its character count against each network's limit;
   - **Ready to approve**, **Needs fixing** (for example over the character limit, containing an `@example` mention or markup, or carrying a link that is neither your booking link nor a portfolio link), or **Missing fact**.
4. **Editing, rejecting, or approving the week:**
   - Click **Edit** on any draft to change its wording, then click **Save edit** (editing clears a **Missing fact** hold).
   - Click **Reject** (with an optional reason) on any draft you want to discard.
   - Click **Approve the week** at the top of the week card to approve every **Ready to approve** draft in one click. Any draft marked **Needs fixing** or **Missing fact** stays behind until you edit or reject it.
5. **To come, Past, cancelling, and week-end expiry:**
   - Approved posts appear under **Approved posts to come**. Editing an approved post moves it back to waiting for your approval; clicking **Cancel** cancels it before its scheduled time arrives.
   - Outreach keeps approved posts inside the agent and hands each target over to the publisher **only when its scheduled time arrives**, inside your working hours. Pausing the agent, turning publishing off, or a stopped network immediately holds back everything not yet handed over.
   - When a week ends, Outreach cancels any drafts or waiting targets left from that week automatically so stale posts never go out late.
   - Once each social network confirms a post, **Posts** displays the live `http://` or `https://` link under **Published, failed and cancelled**.

---

## 9. What stops a network, and how to resume it

If something goes wrong with a social account or a post, Outreach stops **only that network on that agent** and raises an alert so nothing keeps failing in the background. Open **Channels** in the agent's sidebar to see the **Social publishing** table and why a network stopped:

| Reason shown on Channels | Why the network stopped | How to fix and resume |
|---|---|---|
| **Account needs signing in again** | The channel was disabled in the publisher, so it cannot publish until reconnected. *(Note: when a social login token expires silently between posts, the publisher's public channel list does not flag it ahead of time [S2], so it surfaces as **A post failed on the network** on the next post instead.)* | Click **Open the publisher** on **Publishing**, switch to that agent's workspace, sign in to or re-enable the channel in the **Calendar** sidebar, then click **Resume** next to that network on the agent's **Channels** screen. |
| **The publisher refused a post** | The publisher rejected the hand-off before sending it (for example, the account was removed in the publisher, a second account for the same network was added to the workspace, or the request failed validation). | Open **Settings → Connections** on the agent and click **Test** under **Publishing** to confirm the workspace has one active account for that network, fix the channel in the publisher if needed, then click **Resume** on **Channels**. |
| **A post failed on the network** | The publisher accepted the hand-off, but the social network rejected the post (including when an access token expired and needs signing in again) or left it pending for more than 24 hours. | Check the failure message on **Posts** or **Channels**, reconnect the account in the publisher if its login expired, then click **Resume** on **Channels**. |

### Unresolved hand-offs

If the connection between an agent and the publisher drops at the exact moment a post is being handed over, Outreach cannot tell whether the post went out, so **it never retries on its own** (avoiding duplicate posts). Instead, a yellow notice appears at the top of the agent's **Channels** screen:

1. Check your social profile (or the publisher's **Calendar**) first to see whether the post is live.
2. On **Channels**, click **It went out** (which marks the post handed over so the agent checks for its live link) or **It did not** (which records the failed attempt and puts the post back in line to publish during its week).

---

## 10. Turn publishing off

1. Open Outreach's **Publishing** screen (under **All agents**) and click **Turn off**.
2. Outreach stops the publisher first, then its workflow engine, and finally its databases and cache.
3. All **~1.6 GiB** of memory used by the five publishing services is freed right away [S12]. Your workspaces, connected social accounts, saved Mastodon and LinkedIn settings, and workspace keys remain safely stored on disk for the next time you click **Turn on**. While publishing is off, visiting `http://localhost:7809/` shows: *"Publishing is off. Turn it on from Outreach's Publishing screen."*

---

## Facts (for CO-092, CO-097, CO-098, CO-102, and CO-104)

> **Engineering reference only:** this section records the confirmed container, environment, callback, and API specifications that Outreach's code and Compose stack consume. Owners running Outreach never edit or execute anything below.

All engineering facts below were verified on **1 December 2026** (`2026-12-01`) against `gitroomhq/postiz-app` at tag `v2.26.0`, `gitroomhq/postiz-docker-compose`, `gitroomhq/postiz-docs` (`docs.postiz.com`), `temporalio/docker-builds` and `temporalio/temporal` at `v1.28.1`, an isolated five-workspace Docker Compose run on this machine (`S12`), and each social network's official developer documentation.

### F1. Licence and self-hosted capabilities

- **Licence:** `gitroomhq/postiz-app` is licensed under **GNU Affero General Public License v3.0 (`AGPL-3.0`)** [S1]. Outreach runs the unmodified upstream container image as an optional separate service stack (`PRD-v2 §17`, `architecture-fleet §15`) [S1, S3].
- **Nothing R5 needs is paid or cloud-only:** in `v2.26.0`, subscription tiers, channel limits, and monthly post caps are gated solely on `process.env.STRIPE_PUBLISHABLE_KEY` / `process.env.STRIPE_SECRET_KEY` (`PermissionsService.check` in `apps/backend/src/services/auth/permissions/permissions.service.ts` and `UsersController.getSelf` in `apps/backend/src/api/routes/users.controller.ts`) [S2, S5]. With Stripe variables unset, every workspace runs as tier `"ULTIMATE"` (`totalChannels: 10000`, `publicApi` enabled under **Settings → Developers → Public API**) [S2, S5, S6, S12].

### F2. Pinned images, services, ports, startup/shutdown order, memory, and disk

- **Temporal runs without Elasticsearch (`ENABLE_ES=false` + `SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=true`):**
  - Since Temporal Server v1.20, PostgreSQL 12+ supports native SQL Advanced Visibility including custom search attributes without Elasticsearch [S9].
  - In `temporalio/auto-setup:1.28.1` (`auto-setup.sh`, `config_template.yaml`), `DB=postgres12` with `ENABLE_ES=false` configures `visibilityStore: visibility` on PostgreSQL and automatically creates and migrates both the `temporal` and `temporal_visibility` databases [S8, S12].
  - **Critical SQL Visibility detail for CO-097:** Temporal's PostgreSQL `custom_search_attributes` schema provides **at most 3 `Text` custom search attributes** per namespace (`Text01`, `Text02`, `Text03`) [S9, S12]. By default (`SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=false`), `auto-setup.sh` creates two sample `Text` attributes (`CustomStringField` and `CustomTextField`), leaving only 1 `Text` slot — which causes Postiz's `TemporalRegister` (`libraries/nestjs-libraries/src/temporal/temporal.register.ts`, registering `organizationId` and `postId` as `Text`) to fail at boot with `Unable to create search attributes: cannot have more than 3 search attribute of type Text` [S2, S8, S12]. Setting **`SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES: "true"`** on `temporal` skips the sample attributes so Postiz registers `organizationId` (`Text`) and `postId` (`Text`) cleanly on `postgres:17-alpine` without Elasticsearch [S8, S12].
  - **Temporal healthcheck:** `entrypoint.sh` binds `temporal` to its container IP (`BIND_ON_IP`) rather than `127.0.0.1`, and `setup_server` registers the `default` namespace asynchronously right after `cluster health` turns `SERVING` [S8, S12]. CO-097's healthcheck on `temporal` should therefore run `["CMD", "temporal", "operator", "namespace", "describe", "--namespace", "default", "--address", "temporal:7233"]` [S8, S12].
  - `temporal-elasticsearch`, `temporal-ui`, and `temporal-admin-tools` from upstream's example Compose file are **not needed** and are omitted [S3, S8, S12].
- **Shared PostgreSQL image:** using `postgres:17-alpine` for both `postiz-postgres` and `temporal-postgresql` avoids downloading a second PostgreSQL image (`postgres:16`) while satisfying Temporal's `postgres12` driver (PostgreSQL 12+) [S3, S8, S12].
- **Services, pinned images, internal ports, order (`On` / `Off`), measured idle RAM, and `mem_limit`:** all five services sit in Compose profile `publishing`, carry labels `outreach.role: service` and `outreach.group: publishing`, set `restart: unless-stopped`, and **publish zero host ports** (only `outreach` publishes `127.0.0.1:7809:7809`):

| `On` start stage | `Off` stop stage | Service (`container_name` prefix `outreach-`) | Pinned image (`amd64` + `arm64`) | Internal port(s) | Compose networks | Measured idle RAM (5 workspaces) | `mem_limit` |
|---|---|---|---|---|---|---|---|
| 1 — data stores | 3 — last | `postiz-postgres` | `postgres:17-alpine` | `5432/tcp` | `postiz-net` | `30.8 MiB` | `256m` |
| 1 — data stores | 3 — last | `postiz-redis` | `redis:7.2-alpine` | `6379/tcp` | `postiz-net` | `8.6 MiB` | `128m` |
| 1 — data stores | 3 — last | `temporal-postgresql` | `postgres:17-alpine` | `5432/tcp` | `postiz-net` | `98.0 MiB` | `256m` |
| 2 — workflow engine | 2 — second | `temporal` | `temporalio/auto-setup:1.28.1` | `7233/tcp` (gRPC) | `postiz-net` | `205.7 MiB` | `512m` |
| 3 — publisher | 1 — first | `postiz` | `ghcr.io/gitroomhq/postiz-app:v2.26.0` | `5000/tcp` (nginx → `:4200` FE, `/api/` → `:3000` BE; `:3002` orchestrator) | `publish-net`, `postiz-net` | `1.25 GiB` (`1,280 MiB`) | `2048m` |

  - **Total measured idle RAM (5 workspaces, 0 posts):** **`1,623 MiB` (`1.59 GiB` / `1.70 GB`)** across the 5 containers (`0 MB` when `Off`) [S12]. `postiz` gets `mem_limit: 2048m` so `prisma@6.5.0 db push` plus its three Node/PM2 processes (`frontend`, `backend`, `orchestrator`) and `nginx` have startup headroom above the `1.25 GiB` idle RSS [S2, S12].
- **Disk footprint (5 workspaces initialized, nothing posting, 0 media uploads) [S12]:**
  - **Compressed pull size** (4 unique images): **~1.87 GiB** (`linux/arm64`) / **~1.90 GiB** (`linux/amd64`) (`postiz-app:v2.26.0` ~1,547 MiB `arm64` / ~1,566 MiB `amd64`; `temporalio/auto-setup:1.28.1` ~194 MiB `arm64` / ~205 MiB `amd64`; `postgres:17-alpine` ~110 MiB `arm64` / ~112 MiB `amd64`; `redis:7.2-alpine` ~16 MiB `arm64` / ~15 MiB `amd64`).
  - **Unpacked image size on disk:** **`5.24 GB` (`4.88 GiB`, `5,240,811,784` bytes)** across the 4 unique images (`ghcr.io/gitroomhq/postiz-app:v2.26.0` `4.40 GB` / `4,398,087,431` B; `temporalio/auto-setup:1.28.1` `512 MB` / `511,849,730` B; `postgres:17-alpine` `291 MB` / `291,334,268` B; `redis:7.2-alpine` `39.5 MB` / `39,540,355` B).
  - **Initialized data volumes (5 workspaces, 0 uploads):** **`128.9 MB` (`~118 MiB`)** total (`postiz-postgres-data` `53.0 MB` / `50.6 MiB`; `temporal-postgres-data` `76.0 MB` / `67.2 MiB`; `postiz-redis-data` `< 1 MB`; `postiz-uploads` `0 B`; `publishing-config` `< 4 KiB`).
- **Container entrypoint & hardening notes for CO-097:**
  - `ghcr.io/gitroomhq/postiz-app:v2.26.0` (`Dockerfile.dev` on `node:22.23.4-bookworm-slim`) runs as `root`: `nginx` master binds `:5000` and drops workers to user `www` (`var/docker/nginx.conf`), while `pnpm run pm2` runs `pm2 delete all || true && pnpm dlx prisma@6.5.0 db push ... && pnpm run --parallel pm2 && pm2 logs`, writing to `/root/.pm2`, `/root/.cache/pnpm`, `/var/log/nginx`, `/var/lib/nginx`, `/run`, and `/tmp` [S2, S12]. Its default `CMD` (`["sh", "-c", "nginx && pnpm run pm2"]`) **does not source `/config/postiz.env`** (the app scripts pass `dotenv -e ../../.env`, which points to `/app/.env`, absent in the image) [S2, S12]; CO-097's command wrapper must load `/config/postiz.env` when present (`set -a; [ -f /config/postiz.env ] && . /config/postiz.env; set +a; exec sh -c "nginx && pnpm run pm2"`) so `pm2` and all three child apps inherit `MASTODON_*` and `LINKEDIN_*`.
  - `temporalio/auto-setup:1.28.1` runs as user `temporal` (`uid=1000`) and renders `/etc/temporal/config/docker.yaml` at startup via `dockerize`, requiring `/etc/temporal/config` and `/tmp` to be writable [S8].

### F3. Workspaces, accounts, keys, plain HTTP, and cookies

- **One sign-up per agent workspace, `DISABLE_REGISTRATION=false` (architecture-fleet §15.1, #335):**
  - Every `Organization` row in Postiz has its own unique `apiKey` (`OrganizationRepository.createOrgAndUser` in `libraries/nestjs-libraries/src/database/prisma/organizations/organization.repository.ts`), and `PublicAuthMiddleware` (`apps/backend/src/services/auth/public.auth.middleware.ts`) scopes every Public API request strictly to `getOrgByApiKey(auth)` [S2, S12].
  - Postiz `v2.26.0` provides **no** UI or API endpoint for an existing user to create additional `Organization` rows after registration; organizations are created only in `POST /api/auth/register`, and `DISABLE_REGISTRATION=true` (`AuthService.canRegister` in `apps/backend/src/services/auth/auth.service.ts:325-334`) blocks registration once `organizationService.getCount() > 0` [S2, S5]. Customer groups (`Customer`) inside a single organization share that organization's single `apiKey` [S2, S7].
  - Therefore `DISABLE_REGISTRATION` is `"false"` in Compose (protected from outside access because `postiz` publishes no port and the publisher's address answers only through `outreach`'s 7809 listener, behind the owner's session), `RESEND_API_KEY` and `DISALLOW_PLUS` stay unset (so `LOCAL` sign-ups activate immediately without email and accept `+` labels like `you+studio@example.com`), and the owner registers one workspace per publishing agent — optionally inviting their first login via **Settings → Teams → Add another member → Copy Link** to switch workspaces in the top bar [S2, S5, S7, S12].
- **Plain HTTP on `http://localhost:7809` and `NOT_SECURED=true`:**
  - Without `NOT_SECURED`, `AuthController` (`apps/backend/src/api/routes/auth.controller.ts:301-333`) sets `Secure; HttpOnly; SameSite=None` on `auth` and `showorg`, which browsers enforcing HTTPS on `Secure` cookies drop over plain `http://` [S2, S5].
  - With `NOT_SECURED: "true"` (Postiz tests `!process.env.NOT_SECURED`, so any non-empty string enables it; omit the variable to turn it off [S2, S5]), Postiz works over plain `http://` in every browser [S5, S12].
  - **Exact cookies observed in live measurement [S2, S12]** (measured on `127.0.0.1:7809`, before the publisher moved to `localhost:7809`):
    - `auth`: session JWT; `Set-Cookie: auth=<jwt>; Domain=127.0.0.1; Path=/; Expires=<+365d>` (`Secure` absent, `HttpOnly` absent, `SameSite` absent → browser default `SameSite=Lax`).
    - `showorg`: active organization UUID when switching/joining an organization; same attributes (`Domain=127.0.0.1; Path=/; Expires=<+365d>`, no `Secure`, no `HttpOnly`, no `SameSite`).
    - Auxiliary cookies when triggered: `org` (2-day team-invite token on `/?org=...`), `impersonate` (super-admin only), and `i18next` (UI locale) [S2].
    - With `NOT_SECURED=true`, the backend also exposes `auth` and `showorg` response headers, which `LayoutContext` mirrors to `document.cookie` (`Path=/`, host-only `127.0.0.1`) and `customFetch` sends back as `auth` and `showorg` HTTP headers (`nginx.conf` forwards `Auth` and `Showorg` headers to `:3000` and `:4200`) [S2, S12].
  - **The publisher's own host name (invariant R5-7, architecture-web §8):** script can read `auth` and `showorg`, and browsers share a host's cookies across all its ports, so the publisher never shares a host name with Outreach's own pages. On a computer it runs at `localhost:7809`, while the app is at `127.0.0.1:7878`; a browser stores the cookies a `localhost` page sets for `localhost` only. On a server it has its own domain (`OUTREACH_POSTIZ_PUBLIC_URL`, by default `<first label>-postiz.<rest>`).
  - **One way in, on a computer and on a server:** `outreach` listens on `7809` and is the only way to the publisher. Compose publishes it on `127.0.0.1:7809`; on a server, Caddy (or Dokploy's Traefik) routes the publisher's domain to `outreach:7809`. That listener answers only the host name in `OUTREACH_POSTIZ_PUBLIC_URL`, passes a request to `postiz:5000` only with a valid session, removes `outreach_session` from every request it passes on, and drops any `outreach_session` that Postiz tries to set.
  - **How the session reaches the publisher's host:** **Open the publisher** is `GET /api/publishing/open`, behind the sign-in gate. It answers `303` to `<publisher address>/__outreach/handoff?token=<token>`, a random token kept only in `outreach`'s memory, good for 60 seconds and one use. The hand-off, answered by `outreach` and never by Postiz, creates a session of its own for that host, tied to the owner account, and sets it as a host-only cookie (`HttpOnly`, `SameSite=Lax`, `Path=/`, `Secure` on https, gone when the browser closes), then redirects to `/`. `Lax` lets Mastodon's and LinkedIn's sign-in returns, which are cross-site, carry it. No session ever appears in a URL.

### F4. Environment variables (for CO-097 and CO-102)

| Target | Variable | Value / rule |
|---|---|---|
| `.env` (written once by `install.sh`, 32 random bytes hex, preserved on re-run) | `POSTIZ_JWT_SECRET`, `POSTIZ_DB_PASSWORD`, `TEMPORAL_DB_PASSWORD` | Generated when missing |
| `outreach` | `OUTREACH_POSTIZ_UI` | `http://postiz:5000` |
| `outreach` | `OUTREACH_PUBLISHING_DIR` | `/publishing` (volume `publishing-config` mounted read-write) |
| `outreach` (each agent) | `OUTREACH_POSTIZ_API` | `http://postiz:5000/api/public/v1` |
| `postiz` (Compose `environment`) | `MAIN_URL` | `OUTREACH_POSTIZ_PUBLIC_URL`, by default `http://localhost:7809` [S3, S5] |
| `postiz` (Compose `environment`) | `FRONTEND_URL` | `OUTREACH_POSTIZ_PUBLIC_URL`, by default `http://localhost:7809` [S3, S5] |
| `postiz` (Compose `environment`) | `NEXT_PUBLIC_BACKEND_URL` | the same address plus `/api`, by default `http://localhost:7809/api` [S3, S5] |
| `postiz` (Compose `environment`) | `BACKEND_INTERNAL_URL` | `http://localhost:3000` [S3, S5] |
| `postiz` (Compose `environment`) | `JWT_SECRET` | `${POSTIZ_JWT_SECRET}` [S3, S5] |
| `postiz` (Compose `environment`) | `DATABASE_URL` | `postgresql://postiz-user:${POSTIZ_DB_PASSWORD}@postiz-postgres:5432/postiz-db-local` [S3, S5] |
| `postiz` (Compose `environment`) | `REDIS_URL` | `redis://postiz-redis:6379` [S3, S5] |
| `postiz` (Compose `environment`) | `TEMPORAL_ADDRESS` | `temporal:7233` [S3, S5] |
| `postiz` (Compose `environment`) | `IS_GENERAL` | `"true"` [S3, S5] |
| `postiz` (Compose `environment`) | `DISABLE_REGISTRATION` | `"false"` [S2, S5, S12] |
| `postiz` (Compose `environment`) | `NOT_SECURED` | `"true"` [S2, S5, S12] |
| `postiz` (Compose `environment`) | `RUN_CRON` | `"true"` [S3, S5] |
| `postiz` (Compose `environment`) | `STORAGE_PROVIDER`, `UPLOAD_DIRECTORY`, `NEXT_PUBLIC_UPLOAD_DIRECTORY` | `local`, `/uploads`, `/uploads` [S3, S5] |
| `/publishing/postiz.env` (written atomically by `fleet/publish`, mounted `:ro` at `/config/postiz.env` in `postiz`) | `MASTODON_URL`, `MASTODON_CLIENT_ID`, `MASTODON_CLIENT_SECRET` | `https://<host>` (no path or trailing slash) + registered app credentials [S5, S11] |
| `/publishing/postiz.env` | `LINKEDIN_CLIENT_ID`, `LINKEDIN_CLIENT_SECRET` | Owner's LinkedIn developer app credentials [S5, S13] |
| `postiz-postgres` | `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `postiz-user`, `${POSTIZ_DB_PASSWORD}`, `postiz-db-local` [S3] |
| `temporal-postgresql` | `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `temporal`, `${TEMPORAL_DB_PASSWORD}`, `temporal` [S3, S8] |
| `temporal` | `DB`, `DB_PORT`, `POSTGRES_USER`, `POSTGRES_PWD`, `POSTGRES_SEEDS`, `ENABLE_ES`, `SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES`, `TEMPORAL_NAMESPACE` | `postgres12`, `"5432"`, `temporal`, `${TEMPORAL_DB_PASSWORD}`, `temporal-postgresql`, `"false"`, `"true"`, `default` [S3, S8, S12] |

*(Keep `STRIPE_PUBLISHABLE_KEY`, `STRIPE_SECRET_KEY`, `RESEND_API_KEY`, `DISALLOW_PLUS`, and `API_LIMIT` unset on `postiz` [S2, S5].)*

### F5. Sign-in callback paths, OAuth `state`, Mastodon registration, and LinkedIn scopes (for CO-102 and CO-104)

- **Callback paths on `http://localhost:7809`:**
  - **Bluesky (`bluesky`):** **none** (no OAuth redirect). `BlueskyProvider` (`libraries/nestjs-libraries/src/integrations/social/bluesky.provider.ts`) uses `customFields` (`service`, `identifier`, `password`) submitted directly from Postiz's UI via `POST /api/integrations/social-connect/bluesky` (`com.atproto.server.createSession`) [S2, S10, S16].
  - **Mastodon (`mastodon`):** `OUTREACH_POSTIZ_PUBLIC_URL` plus `/integrations/social/mastodon` (`?code=<code>&state=<state>`); the default is `http://localhost:7809/integrations/social/mastodon` [S2, S11].
  - **LinkedIn (`linkedin`, personal profile):** `http://localhost:7809/integrations/social/linkedin` (`?code=<code>&state=<state>`) [S2, S13]. LinkedIn's Developer Portal accepts plain `http://localhost:7809/integrations/social/linkedin` in **Authorized redirect URLs** for local apps when matched character-for-character [S20].
- **OAuth `state` handling (for CO-104):**
  - Postiz enforces one-time OAuth `state` verification in Redis [S2, S22]. Initiating **Add Channel** calls `GET /api/integrations/social/:integration` (`apps/backend/src/api/routes/integrations.controller.ts:1157-1226`), storing `login:${state}` and `organization:${state}` in Redis with `EX 3600` (not in a browser cookie) [S2].
  - On the cross-site `GET /integrations/social/:provider?code=...&state=...` redirect, Next.js `proxy.ts` (`apps/frontend/src/proxy.ts:65-70`) serves the page without requiring Postiz's `auth` cookie, and **the `GET` itself does not consume `state` in Redis** [S2].
  - Only when `<ContinueIntegration>` (`apps/frontend/src/components/launches/continue.integration.tsx`) runs in the browser does it send `POST /api/integrations/social-connect/:provider`, where `NoAuthIntegrationsController.connectSocialMedia` (`apps/backend/src/api/routes/no.auth.integrations.controller.ts:83-135`) verifies and deletes `login:${body.state}` in Redis [S2]. Since R8 the publisher's session cookie is `SameSite=Lax`, so the network's top-level cross-site `GET` back to the callback carries it, and the callback reaches the publisher in the owner's session with no exemption [S2].
- **Mastodon app registration and scopes (for CO-102):**
  - Endpoint: `POST https://<server>/api/v1/apps` (unauthenticated; `application/json` or `application/x-www-form-urlencoded`) [S11, S17].
  - Request fields:
    - `client_name`: `"Outreach"`
    - `redirect_uris`: `OUTREACH_POSTIZ_PUBLIC_URL` plus `/integrations/social/mastodon` (default: `"http://localhost:7809/integrations/social/mastodon"`)
    - `scopes`: `"write:statuses profile write:media"` (space-separated; matches `MastodonProvider.scopes = ['write:statuses', 'profile', 'write:media']` in `mastodon.provider.ts:1060` [S2, S11])
    - `website`: `OUTREACH_POSTIZ_PUBLIC_URL` (default: `"http://localhost:7809"`, optional) [S17]
  - Response (`200 OK`): JSON containing `"client_id"` and `"client_secret"` [S11, S17].
  - Single-server rule: `MastodonProvider` (`identifier = "mastodon"`) reads `process.env.MASTODON_URL` for authorize, token exchange, and status creation (`mastodon.provider.ts:1123,1186,1551`), limiting one Postiz installation to one Mastodon server [S2, S11].
- **LinkedIn developer app products and scopes:**
  - Products: **Share on LinkedIn**, **Sign In with LinkedIn using OpenID Connect**, and **Advertising API** (granted via LinkedIn's request form; app creation requires a verified **LinkedIn Page**) [S13, S19].
  - Exact 7 scopes enforced by `LinkedinProvider.checkScopes` (`linkedin.provider.ts:1792-1800,1956`): `openid`, `profile`, `w_member_social`, `r_basicprofile`, `rw_organization_admin`, `w_organization_social`, `r_organization_social` [S2, S13].

### F6. Public API v1 (`http://postiz:5000/api/public/v1`, for CO-092 and CO-098)

- **Base URL & authentication:** `http://postiz:5000/api/public/v1` (`nginx` on `:5000` strips `/api/` when proxying to NestJS `:3000`'s `@Controller('/public/v1')`) [S2, S6, S12]. Send `Authorization: <apiKey>` (**raw workspace key, no `Bearer ` prefix**); missing or unknown keys return `401` [S2, S6, S12].
- **List workspace channels — `GET /integrations`:**
  - Returns JSON array scoped strictly to that key's workspace: `[{ "id": "...", "name": "...", "identifier": "bluesky" | "mastodon" | "linkedin", "picture": "...", "disabled": false, "profile": "...", "customer": ... }]` (`public.integrations.controller.ts:460-482`) [S2, S6, S12].
- **`refreshNeeded` and `GET /notifications` facts (confirmed against `v2.26.0`, PM decision):**
  - `PublicIntegrationsController.listIntegration` (`public.integrations.controller.ts:460-482`) maps integration rows **without** `refreshNeeded` (only `id`, `name`, `identifier`, `picture`, `disabled`, `profile`, `customer`), while `GET /public/v1/debug/channels` (`public.integrations.controller.ts:484-490`, which returns raw Prisma rows including `refreshNeeded`) is guarded by `@UseGuards(SuperAdminGuard)` (`user.isSuperAdmin`, always `false` for normal sign-ups) [S2, S12].
  - When a channel's token refresh fails, `IntegrationService.disconnectChannel` (`libraries/nestjs-libraries/src/database/prisma/integrations/integration.service.ts:624-644`) sets `refreshNeeded = true` on the database row (leaving `disabled = false`) and writes a free-text notification (`"Could not refresh your <provider> channel..."`), which `PublicIntegrationsController.getNotifications` exposes at `GET /public/v1/notifications` (`public.integrations.controller.ts:528-538`) [S2, S12].
  - Per `architecture-fleet.md` §15.3–§15.4 (PM decision), R5 **does not call `/public/v1/notifications`** or parse notification text: `channel/postiz.Account` carries `ID`, `Network`, `Name`, and `Disabled`; `Disabled == true` triggers `reconnect_needed`, while an expired login (`refreshNeeded == true`) surfaces on the next publish as a failed post (`publish_failed`), stopping the network until the owner signs in again and clicks **Resume**.
- **Publish immediately — `POST /posts`:**
  - Request body (`application/json`):
    ```json
    {
      "type": "now",
      "date": "2026-12-01T12:00:00.000Z",
      "shortLink": false,
      "tags": [],
      "posts": [
        {
          "integration": { "id": "<integration-id>" },
          "value": [{ "content": "<plain-text body>", "image": [] }],
          "settings": { "__type": "<bluesky|mastodon|linkedin>" }
        }
      ]
    }
    ```
    *(`CreatePostDto` validates `date` with `@IsDateString()` even when `type` is `"now"`, where `PostsService.createPost` ignores `body.date` and schedules immediately; `bluesky`, `mastodon`, and `linkedin` require no fields in `settings` beyond `__type` [S2, S6].)*
  - Response (`200`/`201`): `[{ "postId": "<post-id>", "integration": "<integration-id>" }]` (`posts.service.ts:2917-2923`); validation failures return `400` [S2, S6].
- **Read post state & live link — `GET /posts?startDate=<ISO-8601>&endDate=<ISO-8601>`:**
  - Postiz `v2.26.0` has no public single-post read (`GET /public/v1/debug/posts/:id` requires `SuperAdminGuard`), so `Outcome` lists posts across `[now - 48h, now + 1h]` in UTC ISO-8601 and matches `id == externalID` (`posts.repository.ts:3675-3782`) [S2, S6].
  - Response (`200`): `{ "posts": [{ "id": "<post-id>", "state": "QUEUE" | "PUBLISHED" | "ERROR" | "DRAFT", "releaseURL": "...", "releaseId": "...", "error": "...", "publishDate": "..." }] }` [S2, S6].
  - Outcome mapping: `"QUEUE"` (or not yet returned) → `pending`; `"PUBLISHED"` → `published` with `releaseURL`; `"ERROR"` → `failed` with `error` [S2, S7].
- **Create-post rate limit:**
  - Enforced **only** on `POST /public/v1/posts` (`GET` endpoints are unthrottled) [S2, S6].
  - Default `API_LIMIT` in `apps/backend/src/app.module.ts:38-41` is **`90` requests per hour** when `API_LIMIT` is unset (`30` if set to upstream's example value), keyed in Redis per workspace (`${org.id}_posts`, `ttl: 3600000` ms) by `ThrottlerBehindProxyGuard` (`throttler.provider.ts:10-32`), answering **`429 Too Many Requests`** when exceeded [S2, S5, S6]. Five agents at Outreach's caps stay far below this limit.

---

## Sources

All sources below were read and verified on **1 December 2026** (`2026-12-01`):

| ID | Source | What it confirms |
|---|---|---|
| S1 | [gitroomhq/postiz-app `LICENSE` and `v2.26.0` release](https://github.com/gitroomhq/postiz-app/releases/tag/v2.26.0) | `AGPL-3.0` licence; latest stable release `v2.26.0` (published 13 November 2026) and multi-arch image `ghcr.io/gitroomhq/postiz-app:v2.26.0` (`build-containers.yml`) |
| S2 | [gitroomhq/postiz-app `v2.26.0` source tree](https://github.com/gitroomhq/postiz-app/tree/v2.26.0) | `Dockerfile.dev`, `package.json`, `var/docker/nginx.conf`, `auth.controller.ts` & `subdomain.management.ts` (`auth`/`showorg` cookies, `NOT_SECURED`), `auth.service.ts` (`DISABLE_REGISTRATION`), `organization.repository.ts`, `permissions.service.ts`, `public.integrations.controller.ts` (`GET /integrations`, `POST /posts`, `GET /posts`, `GET /notifications`, `SuperAdminGuard` on `/debug/*`), `integration.service.ts` (`refreshNeeded`), `posts.service.ts`, `posts.repository.ts`, `throttler.provider.ts`, `no.auth.integrations.controller.ts`, `bluesky.provider.ts`, `mastodon.provider.ts`, `linkedin.provider.ts`, `temporal.register.ts` |
| S3 | [gitroomhq/postiz-docker-compose `docker-compose.yaml`](https://github.com/gitroomhq/postiz-docker-compose/blob/main/docker-compose.yaml) | Upstream Compose service definitions (`postgres:17-alpine`, `redis:7.2`, `temporalio/auto-setup:1.28.1`), volumes, and environment variables |
| S4 | [Postiz System Requirements](https://docs.postiz.com/installation/system-requirements) and [Architecture](https://docs.postiz.com/architecture) | Required external services (PostgreSQL 14+, Redis 6+, Temporal since v2.12.0, local filesystem storage), port `5000` in official image, and 2 GB floor / 4–8 GB recommended RAM |
| S5 | [Postiz Configuration Reference](https://docs.postiz.com/configuration/reference) and [Self-Host Troubleshooting](https://docs.postiz.com/troubleshooting) | `MAIN_URL`, `FRONTEND_URL`, `NEXT_PUBLIC_BACKEND_URL`, `BACKEND_INTERNAL_URL`, `DISABLE_REGISTRATION`, `NOT_SECURED` over plain HTTP, `API_LIMIT` (default 90/hr), `STRIPE_PUBLISHABLE_KEY` gating plans, `RESEND_API_KEY` gating email activation |
| S6 | [Postiz Public API Overview](https://docs.postiz.com/public-api/introduction), [Create Post](https://docs.postiz.com/public-api/posts/create), [OpenAPI spec](https://github.com/gitroomhq/postiz-docs/blob/main/public-api/openapi.json), and [Developer Settings](https://docs.postiz.com/settings/developers) | `Authorization: <apiKey>` header, `/api/public/v1` endpoints (`GET /integrations`, `POST /posts` with `type: "now"`, `GET /posts`), `__type` provider settings (`bluesky`, `mastodon`, `linkedin`), rate limits (`429`), and copying the workspace API key under Settings → Developers → Public API |
| S7 | [Postiz Concepts](https://docs.postiz.com/concepts), [Where Things Live](https://docs.postiz.com/where-things-live), [Team Members](https://docs.postiz.com/settings/team), and [Client Groups](https://docs.postiz.com/channels/customers) | Organisations vs channels/integrations vs customer groups, organisation creation on registration, team invite links (`Copy Link`), top-bar organisation switcher, and post states (`DRAFT`, `QUEUE`, `PUBLISHED`, `ERROR`) |
| S8 | [temporalio/docker-builds `auto-setup.sh` & `entrypoint.sh` (`v1.28.1`)](https://github.com/temporalio/docker-builds/blob/v1.28.1/docker/auto-setup.sh) and [temporalio/temporal `config_template.yaml` (`v1.28.1`)](https://github.com/temporalio/temporal/blob/v1.28.1/docker/config_template.yaml) | `ENABLE_ES=false` default, `SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=true` skipping sample `Text` attributes, `BIND_ON_IP` listener address, `visibilityStore: visibility` on `DB=postgres12`, and automatic setup of `temporal` and `temporal_visibility` databases without Elasticsearch |
| S9 | [Temporal SQL Visibility & Custom Search Attributes](https://docs.temporal.io/visibility) | Native Advanced Visibility on PostgreSQL 12+ since Temporal Server v1.20 without Elasticsearch, and PostgreSQL's 3-slot `Text` custom search attribute table limit |
| S10 | [Postiz Bluesky Provider Guide](https://docs.postiz.com/providers/bluesky) and [Bluesky API Settings](https://docs.postiz.com/public-api/providers/bluesky) | Direct UI connection with service URL, handle, and app password; zero environment variables; `__type: "bluesky"` |
| S11 | [Postiz Mastodon Provider Guide](https://docs.postiz.com/providers/mastodon) and [Mastodon API Settings](https://docs.postiz.com/public-api/providers/mastodon) | `POST /api/v1/apps` registration, redirect URI `{FRONTEND_URL}/integrations/social/mastodon`, scopes `write:statuses write:media profile`, `MASTODON_URL` / `MASTODON_CLIENT_ID` / `MASTODON_CLIENT_SECRET`, single-instance `MASTODON_URL` |
| S12 | Local isolated OCI manifest & Docker Compose measurement (`CO-094`, 1 December 2026) | Compressed (`~1.87–1.90 GiB`) and unpacked (`5.24 GB`) image sizes, `SKIP_ADD_CUSTOM_SEARCH_ATTRIBUTES=true` with `postId` + `organizationId` `Text` attributes on `postgres:17-alpine`, `auth` cookie attributes under `NOT_SECURED=true`, 5 `ULTIMATE` workspaces with 5 distinct API keys, `1.59 GiB` (`1,623 MiB`) idle RAM across the 5 containers, and `128.9 MB` initialized volume disk |
| S13 | [Postiz LinkedIn Provider Guide](https://docs.postiz.com/providers/linkedin) | Required LinkedIn products (Share on LinkedIn, Advertising API + request form, Sign In with LinkedIn using OpenID Connect), all 7 required OAuth scopes, `NotEnoughScopes` failure without Advertising API, redirect URI `{FRONTEND_URL}/integrations/social/linkedin` |
| S14 | [Postiz Facebook](https://docs.postiz.com/providers/facebook), [Instagram](https://docs.postiz.com/providers/instagram), and [Threads](https://docs.postiz.com/providers/threads) Provider Guides | Meta developer app setup, Live mode visibility requirement, Facebook Page requirement, Instagram Professional account requirement, and advanced permission scopes |
| S15 | [Postiz X (Twitter) Provider Guide](https://docs.postiz.com/providers/x-twitter) | X developer app setup (OAuth 1.0a Native App + v2 API) and `X_API_KEY` / `X_API_SECRET` |
| S16 | [Bluesky AT Protocol `createSession` Docs](https://docs.bsky.app/docs/api/com-atproto-server-create-session) and [App Passwords Settings](https://bsky.app/settings/app-passwords) | Free App Password authentication (`xxxx-xxxx-xxxx-xxxx`) under Settings → Privacy and Security → App Passwords, optional DM scope left off, no developer app needed |
| S17 | [Mastodon `POST /api/v1/apps` API Docs](https://docs.joinmastodon.org/methods/apps/) and [OAuth Scopes](https://docs.joinmastodon.org/api/oauth-scopes/) | Public unauthenticated OAuth client registration endpoint, parameters (`client_name`, `redirect_uris`, `scopes`, `website`), and granular `write:statuses`, `write:media`, `profile` scopes |
| S18 | [Mastodon Profile `agent` Flag & Account Credentials Docs](https://docs.joinmastodon.org/methods/accounts/#update_credentials) | Mastodon's `agent` ("This is an automated account") profile flag indicating automated posting to servers and users |
| S19 | [LinkedIn Developer Portal — Create an App, Page Verification, and Share on LinkedIn](https://learn.microsoft.com/en-us/linkedin/consumer/integrations/self-serve/share-on-linkedin) | Mandatory LinkedIn Company Page association and Page admin verification when creating a LinkedIn developer app; `w_member_social` scope |
| S20 | [LinkedIn 3-Legged OAuth 2.0 & Refresh Tokens](https://learn.microsoft.com/en-us/linkedin/shared/authentication/authorization-code-flow) | Exact `redirect_uri` matching, plain `http://` allowed on `localhost` / `127.0.0.1` for local apps, and programmatic refresh token restrictions |
| S21 | [Meta Graph API Pages Publishing](https://developers.facebook.com/docs/pages-api/posts/), [Instagram Content Publishing](https://developers.facebook.com/docs/instagram-platform/content-publishing/), [App Review](https://developers.facebook.com/docs/resp-plat-initiatives/individual-processes/app-review/), and [Business Verification](https://developers.facebook.com/docs/development/release/business-verification/) | $0 API fee, Facebook Page-only publishing (`pages_manage_posts`), Instagram Professional account requirement (`instagram_content_publish`), and Meta App Review + Business Verification for Live public access |
| S22 | [Postiz OAuth Connect Troubleshooting](https://docs.postiz.com/troubleshooting/oauth-connect) | One-time CSRF `state` check on social OAuth callbacks and `"Invalid state"` error on mismatch or reuse |
| S23 | [X Developer Platform Pricing & Pay-Per-Use Credits](https://docs.x.com/) | Retirement of free posting tiers for new apps; pay-per-use credit pricing ($0.015 per standard post create, $0.200 per post create containing a URL) |
