# Signing in to LinkedIn in a browser environment

This guide is for anyone running Outreach — you do not need to be an engineer. Once Outreach is installed on your computer ([Installing Outreach on your computer](../guide/install.md)), **everything below happens in your web browser**: you never type another terminal command and never open or edit a file.

Signing in to LinkedIn is always **your step, by hand**, inside Outreach's live browser view. **No agent, background service, AI model, or worker ever sees, stores, logs, or types your LinkedIn password** ([PRD v1 §6.4](../PRD.md#64-channels), [PRD-v2 §11.2–§11.3](../PRD-v2.md#112-everything-else), [architecture-fleet §16](../architecture-fleet.md#16-r6-browser-channels)).

Every name, email address, and web address in this guide (`Sam Rivera`, `sam.rivera@example.com`, `northlane.example/call`, `linkedin.example`) is a placeholder; use your own.

---

## 1. Before any step: LinkedIn's terms, what an environment is, and what it costs in memory

Read this section and make your own decision about LinkedIn's terms before creating an environment or signing in.

### 1.1 Your decision on LinkedIn's terms

LinkedIn's current [User Agreement](https://www.linkedin.com/legal/user-agreement) (effective **3 November 2025**, read **1 December 2026**), like every major social network's terms, forbids automated use:

- **Section 8.2 ("Don'ts")** prohibits using bots, scripts, crawlers, browser add-ons, or other automated software to access LinkedIn, scrape or copy posts and profiles (including public ones), add contacts, comment on posts, or send messages. It also requires each member to keep only one account in their own real name, and not to share sign-in credentials.
- **Section 3.4 ("Limits")** states that LinkedIn may limit how you connect and contact people, and reserves the right to **restrict, suspend, or close (terminate) your account** if you break the User Agreement.

In plain words: **using a LinkedIn account through an Outreach browser environment breaks LinkedIn's User Agreement, and LinkedIn may restrict, suspend, or close the account.**

Outreach is built to keep risk low — daily limits start at 2 actions a day and stay small, agents act only after a person's own post or reply gives a clear reason, every comment, connection request, and message waits for your one-by-one approval, and the account stops at once on any sign-in prompt, verification check, warning, or unrecognised page. **Those safeguards lower the chance of restriction; they do not remove it.**

Whether to connect a LinkedIn account here, and whether you are comfortable risking that account, is **your decision alone**. Outreach requires you to accept that risk on screen before adding LinkedIn, and records the time you accepted. *This guide is not legal advice.*

If you decide **not** to automate LinkedIn in a browser, stop here — your cold email outreach and optional broadcast social posting ([Publishing social posts](social-publishing.md)) work without any browser environment.

### 1.2 What an environment is

An **environment** is one isolated, ordinary Chromium web browser running quietly in the background on your Mac or Linux computer, with its own saved sign-in session and daily limits:

- **Nothing opens on your desktop:** the browser runs on a hidden virtual screen inside Outreach, so windows never pop up over your work while you use your computer. If your computer sleeps, Outreach resumes at its normal pace when it wakes.
- **Kept separate from your agents:** agents never connect to the browser directly and never receive cookies, web pages, screenshots, or the live browser view. The `outreach` service opens a fresh browser tab for one task at a time, closes that tab as soon as the step finishes, and gives an agent only the plain text of matching posts or replies from people that agent already holds. Your personal LinkedIn conversations with friends, colleagues, or clients that no agent contacted stay unread by every agent.
- **Your own internet connection:** every environment reaches LinkedIn directly over your computer's normal internet connection.

### 1.3 What an environment costs in memory

You can set up **up to 5 environments** in Outreach. Unused browser places stay **Stopped** and use **0 MB** of memory until an environment is created and used.

Measured memory use per browser environment (measured **1 December 2026**):

| State | Memory on your computer |
|---|---|
| **Stopped (unused)** | **0 MB** — Outreach keeps unused browser places stopped. |
| **Running, idle** | About **220 MB** of active memory (around **285 MB** counting cached files). |
| **Running, reading pages or open in the browser view** | About **300 to 345 MB** of active memory (up to around **510 MB** peak counting cached page files). Opening the live browser view adds almost no extra memory. |
| **Hard limit per browser** | **1 GB** (including up to **256 MB** of temporary working space), so a heavy page cannot run away with your computer's memory. |
| **Saved profile on disk** | About **3 to 7 MB** at first, growing slightly with normal browser cache. |

On a computer with **8 GB of memory**, running four or five separate browsers at the same time — especially alongside your own apps or optional social publishing — uses a noticeable share of your memory. Give agents separate environments only when they represent different people with separate LinkedIn accounts; when two agents use the same LinkedIn account, let them **share one environment** so only one browser runs. You can check every browser's live memory and CPU at any time on **Browsers**, the **All agents** overview and **Resources**.

---

## 2. Creating an environment and choosing which agents use it

Sign in to Outreach (`http://127.0.0.1:7878` on a computer, or your own domain on a server) and choose **All agents** in the agent switcher at the top of the sidebar. All environment setup happens there.

### Own environment vs shared environment

Each agent can use **its own** browser environment, **share** another agent's environment, or use **None**:

- **Its own:** the agent gets a dedicated browser, its own LinkedIn sign-in, and that account's full daily limits to itself. Choose this when two agents speak as two different people with separate LinkedIn accounts.
- **Shared across agents:** two or more agents use the same browser and the same signed-in LinkedIn account. Sharing means two things:
  1. **The agents take turns one action at a time:** Outreach grants a short turn (a lease of up to **2 minutes** for a single search, inbox check, or send) to one agent at a time, in a fresh tab that closes when the turn ends. Two agents never read or click in the account at the same moment. While one agent has a turn, any other agent waits calmly until its scheduled retry time. On **Browsers**, the **Using it now** column shows **Agent 2's turn** *(or whichever agent holds the turn)*, **Free**, or **You're in the view**.
  2. **They share one set of daily caps and one 14-day ramp:** every comment, connection request, message, post search, and inbox check across all agents sharing that browser counts toward **one shared daily total** for that LinkedIn account (marked **Shared** / **Shared by 2 agents** on **Browsers**, the environment's page, and the **All agents** overview). On that overview and **Resources**, a shared browser's memory is counted once rather than twice.
  - **Agents still stay strangers to each other:** on an agent's own **Channels** screen, sharing appears only as **Shared with another agent** (never naming the other agent). Once one agent contacts a person on LinkedIn, that agent holds them in the shared contact register so your other agents skip them, and from the LinkedIn inbox each agent receives only items from the people it holds.
- **None:** the agent uses no browser channel; cold email and social post publishing keep working as normal.

### Option A: Create an environment on Environments, then assign agents

1. Under **All agents**, click **Browsers** in the sidebar.
2. Click **New environment** at the top right (or scroll to **New environment** near the bottom of the page).
3. Enter a clear **Environment name** (such as `Studio browser` — **Place** shows which of the 5 places is free, such as `Place 5 of 5 free`) and click **New environment**. Outreach starts the background browser automatically, and it appears under **All environments**.
4. Under **All agents**, click **Agents** in the sidebar, then the agent's name to open its page.
5. In the **Browser** card on the right, click that browser (for example **Studio's browser**) so it shows **Selected**, and click **Save**. Repeat for any other agent that should share that same LinkedIn account. Changes take effect at each agent's next turn.

### Option B: Create an agent's own browser straight from its page

1. Under **All agents**, click **Agents** in the sidebar, then the agent's name.
2. In the **Browser** card on the right, choose **Its own** (*"Creates a separate browser named after `<agent name>`, with its own sign-ins and daily caps"*) and click **Save**.
3. Outreach creates and starts the environment for that agent automatically. Click the **Open `<environment name>`** link at the bottom of the **Browser** card (or open **Browsers** in the sidebar) to add LinkedIn next.

> **Archiving an unused environment later:** to stop an environment and free its place among the 5 slots, first open every agent using it, set **Browser** to another environment or **None**, and click **Save**. Then open the environment under **Browsers**, scroll to **Archive environment**, and click **Archive** (**Archive** stays disabled while any active agent uses the environment).

---

## 3. Adding LinkedIn and signing in by hand

### Step 1: Add LinkedIn and accept the terms statement

1. Under **All agents**, click **Browsers** in the sidebar and click your environment's name (or click **Open** on its row).
2. Scroll to **Add a network** and make sure **Network** shows **LinkedIn**.
3. Read the **Platform terms and account risk** statement.
4. If you have decided to accept that risk (section 1.1), tick **I accept this risk: LinkedIn's terms forbid automated use, and this account may be restricted, suspended or closed.** and click **Add network**.
   - Outreach refuses to add the network if the box is unticked, and records the time you accepted with the account.
5. A **LinkedIn** card appears on the environment's page marked **Signed out**. Neither reading nor sending runs yet.

### Step 2: Open the browser view and sign in by hand (including two-step verification)

1. On the **LinkedIn** card, click **Sign in** (or click **Open browser view** at the top right of the environment's page, or **Sign in** on **Browsers**).
2. Outreach opens **Sign in to LinkedIn · `<environment name>`**, showing the environment's live browser inside the **Live browser screen** frame with the yellow badge **You're in the view**:
   - **Agents wait while the view is open:** Outreach finishes any single step already in progress and holds the browser for you until you press **Done** or close the page.
   - **Your password goes only to LinkedIn:** Outreach passes the screen and your keystrokes straight through to that browser without seeing, logging, or storing what you type.
   - *What you see on a fresh browser:* if the browser inside **Live browser screen** opens on a blank page, click the address bar inside that live browser window, type `https://www.linkedin.com/login`, and press Return. (If you see a small Chromium notice bar at the top mentioning an unsupported sandbox flag, ignore or close it — that bar is normal inside Outreach's isolated container, and Outreach leaves browser notices visible rather than hiding them.)
3. Inside the **Live browser screen**, click LinkedIn's **Email or phone** field, type your LinkedIn address or phone number (for example `sam.rivera@example.com`), type your **Password**, and click LinkedIn's **Sign in** button.
4. **If LinkedIn asks for two-step verification, complete it yourself right inside the view:**
   - Keep your phone, authenticator app, or email open beside you. Outreach never asks for your two-step verification secret key or generates codes on your behalf.
   - **Authenticator app or SMS / email code:** type the 6-digit code from your authenticator app, text message, or email straight into LinkedIn inside the **Live browser screen** and submit it.
   - **LinkedIn mobile app push prompt:** if LinkedIn sends a sign-in prompt to the LinkedIn app on your phone (*"Yes, it's me"* / *"Approve"*), tap to approve it on your phone and wait until the **Live browser screen** loads your LinkedIn home feed.
   - **Remember this browser:** if LinkedIn offers a checkbox to recognise or remember this device, leave it ticked so the environment's saved profile stays signed in across restarts.
5. Wait until you see your normal signed-in LinkedIn home feed inside the **Live browser screen**, then click **Done** at the top right (or **Done, back to `<environment name>`** below the screen) to release your hold and return to the environment's page.
   - *(If the view instead says **This browser is stopped.**, click **Back to Environments** and make sure the environment has not been archived and is running.)*

### Step 3: Press "I've signed in"

1. Back on the environment's page, click **I've signed in** on the **LinkedIn** card.
2. Outreach takes a brief hold on the browser, opens LinkedIn's home page in a fresh tab, checks **only** whether the session shows a signed-in account (reading nothing else), and closes that tab.
3. When the check passes, the **LinkedIn** card moves from **Signed out** to **Reading only** and records the **Sign-in checked** time.
   - If the badge remains **Signed out**, click **Sign in** again to confirm LinkedIn finished every verification step and reached your home feed, click **Done**, and press **I've signed in** once more.

---

## 4. Reading only: what to check for a few days before pressing "Go live"

Every newly signed-in LinkedIn account starts in **Reading only** — the **Go live** button appears only on an account in **Reading only**, and **Turn on** on an agent's **Channels** screen stays hidden until the account is **Live**.

While in **Reading only**, agents **never** post comments, send connection requests, or send messages. They may only search public posts and check the inbox within daily read limits (**up to 10 post searches** and **up to 48 inbox checks** per account per day). Because Outreach's LinkedIn reader was built against synthetic test pages rather than live accounts, **Reading only** lets you verify for **2 to 3 days** that real LinkedIn pages read cleanly on your account and that your agents are finding the right people before anything is sent in your name.

### Give the agent LinkedIn phrases to watch (if not set up yet)

1. Choose the agent in the agent switcher at the top of the sidebar, then click **Campaigns**.
2. Create or edit a **LinkedIn** campaign that finds people by posts, enter **1 to 10 phrases** (up to **100 characters** each — everyday phrases prospects write when asking for help, such as `patients calling to book because online form`), set **Status** to **Active**, and save. Each phrase runs at most **one search per day**.

### What to check over 2 to 3 days

1. **The environment stays healthy (`All agents → Browsers → <environment name>`):**
   - Check that the **LinkedIn** card stays in **Reading only** without stopping on a sign-in prompt or unrecognised page, and glance at the bottom bar (`Reads today: X of 10 post searches and Y of 48 inbox checks`).
2. **The people and posts found (the agent's **Leads**):**
   - Click people the agent found on LinkedIn (`Kind: Person`, `Network: LinkedIn`).
   - On each person's page, inspect the **Signals** card: read the **Matching post** quotation word for word and click the post link beneath it to open the post in a normal tab. Make sure the phrases are finding real potential clients asking for help — not competitors, job listings, or unrelated posts. If the matches are noisy, refine the phrases on **Campaigns** before going live.
3. **The comments drafted (the agent's **Approvals**, filter `Social`):**
   - Every 15 minutes, the agent drafts responses for new signals — stopping once waiting and scheduled drafts for an action reach **one day's cap**, so unreviewed drafts never pile up.
   - Open **Approvals**, select **Social**, and read the **Drafted comment** cards beside each **Signal that allows this action** (**Matching post**). Check that every draft uses only facts from your saved profile/brief and the quoted post, carries no links, and sounds like you. **Edit** or **Reject** anything you would not post yourself. *(Even if you press **Approve** during **Reading only**, nothing goes out while the account is not **Live**.)*

### Pressing "Go live" when ready

1. When you are happy with the people and drafts after a few days in **Reading only**, open **All agents → Browsers** and click your environment.
2. On the **LinkedIn** card, press **Go live**. The account's badge changes from **Reading only** to **Live**.
3. Open each agent that uses this browser (switch to it and open **Channels**). On the **LinkedIn** card (which now shows **Account: Live** and **Paused on this agent**), click **Turn on** so it changes to **Working**.

---

## 5. Live: daily caps, the 14-day ramp, and one-by-one approval

### The account's caps and 14-day ramp

The moment you press **Go live**, Outreach starts a **14-day account ramp** on that LinkedIn account (shown in the **Today's actions** / **Used today** / **14-day account ramp** table on the environment's page):

| Action | Day 1 (when you press Go live) | Rises over | Full account cap (from day 15 onward) |
|---|---|---|---|
| **Comments** | **2 a day** | 14 days, in a straight line | **10 a day** |
| **Connection requests** | **2 a day** | 14 days, in a straight line | **10 a day** |
| **Messages** | **2 a day** | 14 days, in a straight line | **15 a day** |

- **Shared across agents on the same browser:** if two or more agents share the environment, every agent's actions count together against this **one** account ramp and cap. Each agent also enforces its own daily agent caps on **Channels** (`10` comments, `10` connection requests, and `15` messages a day), spaces actions at least **90 seconds** apart, and acts only during its **Working hours**.
- **LinkedIn's own monthly limit on free accounts:** LinkedIn allows free accounts to attach a personalised note (up to **200 characters**) to at most **3 connection requests per month** (LinkedIn Premium accounts do not have that 3-note monthly limit). If a free account has used its 3 notes for the month, Outreach leaves further connection requests unsent rather than dropping your approved note, and does not stop the account.
- **Read limits continue:** up to **10 post searches** and **48 inbox checks** per account per day.

### Contact only after a signal

Outreach never sends cold mass connection requests or cold direct messages. Every LinkedIn action is checked against the recorded **signals** on that person (shown on **Approvals** and on the person's **Leads** page under **Signals** and **What signals allow**):

| Signal recorded | What it means | What it allows |
|---|---|---|
| **Matching post** | A search found the person's public post matching a campaign phrase | A **Comment on post** (plain text, no links) or a **Connection request** |
| **Replied to your comment** | The person answered a comment you approved | A **Connection request** whose plain-text **Note** names their reply (no links) |
| **Accepted your connection request** | The person accepted a connection request you approved | A **Message** (plain text; may include only your profile's booking link, such as `northlane.example/call`) |
| **Sent you a message** | The person wrote to you in a conversation that needs an answer | A **Message (answer)** (plain text; may include only your booking link) |

- **Stop requests protect every agent:** if someone replies on LinkedIn asking you to stop, Outreach marks them **Do not contact** and adds them to the shared do-not-contact list across all your agents so no agent ever contacts them again.
- **Using your account by hand:** you can keep using your LinkedIn account normally. Whenever Outreach checks the inbox and sees a message sent by you by hand in a tracked person's thread, it marks that person as handled by you and stops acting on its own so it never talks over you.

### Every comment, connection request, and message waits for your approval

Open an agent's **Approvals** screen and click **Social**:

- Every item — **LinkedIn · Comment on post**, **LinkedIn · Connection request** (showing **Connection request · Note**), **LinkedIn · Message**, and **LinkedIn · Message (answer)** — waits for your decision **one at a time**, right beneath the **Signal that allows this action** (with the quoted post or reply and link).
- Click **Approve** to allow that single item to go out at the next slot inside working hours, **Edit** to rewrite it first, **Snooze** to revisit it later, or **Reject** to discard it.
- **Never automatic:** unlike cold email sequences, LinkedIn actions **never** earn **Trusted** status, never use spot checks, and have **no auto-approve setting**. Nothing goes out on LinkedIn without your click on **Approve**.
- **Unknown outcomes are never retried:** if the connection drops right after the final click so Outreach cannot tell whether LinkedIn accepted an action, Outreach never retries it automatically (preventing duplicates). Instead, the agent's **Channels** screen shows a warning banner (*"sends may or may not have gone out"*); check LinkedIn yourself, then click **It was sent** or **It was not sent**.

---

## 6. When an account stops: what each stop means, why Outreach never works around it, and the steps back

Whenever LinkedIn shows anything unexpected during a post search, an inbox check, or right before sending, Outreach **stops that LinkedIn account immediately** for **every agent sharing that environment**. It surfaces **LinkedIn stopped** at the top of **Needs you** under **All agents**, marks the account red on **Browsers** and the environment's page, and hides **Turn on** on each agent's **Channels** screen.

### What each stop reason means

On the environment's page, Outreach names which of four stop reasons occurred:

1. **Asked to sign in again** (`Stopped: asked to sign in again`): LinkedIn showed a sign-in page instead of your signed-in feed — typically because your session expired, you changed your password, or you signed out of devices on LinkedIn.
2. **Asked for a verification step** (`Stopped: asked for a verification step`): LinkedIn asked for a verification code, checkpoint, puzzle, captcha, or security check to confirm a person is present.
3. **Showed an unusual-activity warning** (`Stopped: showed an unusual-activity warning`): LinkedIn displayed a warning or restriction notice about automated or unusual activity on your account.
4. **Page layout was not recognised** (`Stopped: page layout was not recognised`): LinkedIn changed how a page is structured, so Outreach could no longer tell with certainty where to read or click safely.

### Why Outreach never tries to work around a stop

Your LinkedIn account is worth far more than any outreach batch. Retrying a login automatically, guessing where to click on a changed page, or trying to solve or get past a security check is what turns a routine sign-in check or warning into a permanent account ban — and would violate LinkedIn's security controls even further. Stopping on the first sign of trouble leaves your account untouched until you inspect it yourself.

### The steps back

First, check **which** reason stopped the account:

- If it stopped with **Showed an unusual-activity warning**, take the warning seriously: open the view to read LinkedIn's notice in full, and consider leaving the account off Outreach for a long rest — or switching your agent's **Browser** to **None** on its page under **Agents** if you do not want to risk further restriction.
- If it stopped with **Page layout was not recognised**, LinkedIn updated its page design. Leave the account paused until you install an Outreach update made for the new layout, or it will safely stop on that page again.

When you are ready to bring a stopped account back, follow **Two steps to bring this account back** on the environment's page (`All agents → Browsers → <environment name>`):

1. Press **Sign in** on the **LinkedIn** card to open **Sign in to LinkedIn · `<environment name>`**. Inside the **Live browser screen**, sign in to LinkedIn yourself (or complete any verification check LinkedIn asks for by hand), wait until your normal home feed loads, and press **Done**.
2. Back on the environment's page, press **I've signed in**. Outreach checks the session in a fresh tab and returns the account to **Reading only** — **never straight back to Live**.
3. Once you are ready for agents to act again, press **Go live** on the **LinkedIn** card (which starts a fresh **14-day account ramp** at 2 of each action a day), and check each agent's **Channels** screen to click **Turn on** if that agent's LinkedIn channel was paused.

---

## 7. What Outreach never does

These boundaries are part of Outreach itself — no screen, setting, or file turns them off:

- **Never solves or bypasses captchas or verification checks:** any puzzle, security code, checkpoint, or human-verification prompt stops the account at once and waits for you.
- **Never uses proxies, VPNs, or rotating addresses:** every browser environment uses your computer's own internet connection directly.
- **Never creates accounts, runs fake profiles, or keeps your password:** Outreach never registers accounts, never asks for your LinkedIn password or two-step verification secret, and never logs, inspects, or stores what you type in the live browser view.
- **Never hides that it is automated or spoofs browser fingerprints:** each environment runs an unmodified, ordinary Chromium browser with standard headers and Origin checks — no stealth extensions, no fake device fingerprints, no fake mouse movements, and no hidden browser warning bars.
- **Never sends without a signal, without your approval, or past the caps:** every comment, connection request, and message must match a recorded signal from that person, receive your individual click on **Approve**, pass the shared do-not-contact list, and stay inside the account's 14-day ramp and daily caps.

---

## Sources

All external documentation and measurements cited in this runbook were read and verified on **1 December 2026** (`2026-12-01`):

- **LinkedIn User Agreement** (effective **3 November 2025**, read **1 December 2026**): <https://www.linkedin.com/legal/user-agreement> — Section 3.4 (*"Limits"*: account limits, restriction, suspension, and termination) and Section 8.2 (*"Don'ts"*: prohibition on agents, scripts, crawlers, scraping, and automated access, contact requests, comments, and messaging; single real-name account rule).
- **LinkedIn Help — Personalize invitations to connect** (read **1 December 2026**): <https://www.linkedin.com/help/linkedin/answer/a563153> — 200-character limit per invitation note, and 3 personalised invitation notes per month on free LinkedIn accounts.
- **Browser environment memory measurements** (measured **1 December 2026** on Outreach's hardened Debian Chromium environment): idle working set (~217 MiB / ~285 MiB with file cache), active page and live-view working set (~299–343 MiB / ~483–510 MiB with file cache), 1 GB container ceiling (with 256 MB temporary scratch space), and 0 MB when stopped.
