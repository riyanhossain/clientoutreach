# Outreach v2 — a fleet of bots

Date: 2026-11-16
Status: Approved by the owner, 2026-11-16. Fleet architecture: [architecture-fleet.md](./architecture-fleet.md)

This document changes and extends [PRD.md](./PRD.md) (version 1, built as releases R0 and R1). Where the two differ, this one wins. Anything version 1 says that is not mentioned here still holds: the safety rules, the country rules, the three-step email sequence, the "stated facts only" rule and the action log.

Items marked **(proposal)** are calls made by the author, not decisions the owner has confirmed.

## 1. Intent

Version 1 is one bot that finds web-development clients by email. The owner now wants a small fleet: **up to five bots, each with its own job**. One hunts clients for one kind of business, another for a different one, a third promotes a product. The owner describes the job; the bot works out a strategy for each channel, or the owner dictates it. All of them run in the background on the owner's Mac without ever opening a window, and one main screen shows what every bot is doing and what it is costing.

The owner also wants to **send cold email in volume**, and to **use existing open-source software** wherever it does the job, instead of building everything.

## 2. What changes from version 1

| Area | Version 1 | Version 2 |
|---|---|---|
| Bots | One, implicit | Up to five, each a named bot in its own container, with its own brief, strategy, identity, senders, budget, database and environment |
| What a bot is for | Web-development clients | Any client hunt, or promoting a product; set by the owner's brief |
| Strategy | Fixed in the PRD | Written per bot and per channel: proposed by the bot, edited or dictated by the owner |
| Email volume | 20 new contacts a day from one Gmail alias | About 300 a day across the fleet, from a pool of mailboxes on the owner's own mail server |
| Cost rule | Zero, apart from the model | A small fixed cost is accepted: a rented server and domains for mail |
| Where it runs | A native program under launchd | Docker Compose on the Mac (OrbStack); mail server on the rented server |
| Lead sources | Map data plus a website check | Map data, web search and page extraction, for any niche |
| Social posting | Browser only | Open-source publisher over free official APIs where they exist; browser for the rest |
| Browser | The owner's visible Chrome | Headless Chromium in a container per environment; nothing appears on screen |
| Approval | Everything, always | Everything at first; a campaign that earns trust sends on its own, with spot checks |
| Alerts | macOS notifications | Dashboard, plus an email to the owner for urgent items |
| Main screen | One bot's overview | The fleet: every bot's state, output, tokens, cost and resource use |

## 3. Goals, non-goals, anti-goals

### Goals

1. Run up to five bots at once, each doing a different job, without them interfering with each other or with the owner's use of the Mac.
2. Let the owner start a bot from a written brief and get a strategy they can approve, edit or replace.
3. Send about 300 new cold emails a day across the fleet while keeping every mailbox healthy.
4. Show, on one screen, each bot's results, token use, cost and CPU, memory and network use.
5. Reuse open-source software where it is good enough, and keep the tested code from R0 and R1 where it is not.

### Non-goals

- More than five bots, or bots for other people. Still one owner.
- Hosting the bots themselves in the cloud. Only the mail server is rented. Nothing in the design should block moving the rest later.
- Replacing the email sequencer, lead store or reply handling with outside tools. The research found none that does one-to-one sequences with reliable reply handling.
- A separate CRM or shared-inbox product.
- Detection evasion of any kind: no fingerprint spoofing, proxy rotation, captcha solving or account farms.

### Anti-goals

Version 1's anti-goals stand. Version 2 adds:

- **One bot's mistake taking down the others.** A banned account, a blocklisted mailbox or a runaway budget stops that bot only.
- **The mail server's address getting blocklisted.** Every mailbox sends through it, so this would stop all email at once.
- **The same person hearing from two of the owner's bots.**
- **Volume outrunning the owner's attention**, so that hundreds of unread drafts or unanswered replies pile up.

## 4. Decisions made by the owner

- Approach: extend the existing Go core into a multi-bot system (option A in §5).
- Container runtime: OrbStack.
- Mail: rent a server and buy domains; the bots may send through a mail server the owner runs there.
- The proposals in this document, including the three goals, one container per bot, trusted sending and the mailbox health limits (approved 2026-11-16).
- "Product promotion" means marketing a product through social media or any other channel the bot has. Such a bot takes the goal `get_signups` or `grow_audience`, leads with the social channels, and may use email where the country rules allow.

## 5. Approaches considered

| Approach | Trade-off | Outcome |
|---|---|---|
| **A. Extend the Go core** | Keeps 33,000 lines of tested code and one safety guard. The bot's "thinking" is plain model calls we control. More to build than adopting an agent product. | **Chosen by the owner** |
| B. Agent-first (a Hermes Agent container per bot) | More autonomy with less code. Unproven for outreach, unpredictable token use, and its own scheduler and memory would compete with the safety guard. | Rejected |
| C. Workflow-tool-first (n8n or Activepieces plus a CRM, an inbox tool and a mailer) | Reuses the most outside software. Ten or more containers, weak reply handling for cold email, and n8n is not open source. Discards the existing code. | Rejected |

Smaller choices:

| Question | Options | Outcome |
|---|---|---|
| Cold-email software | Mautic, listmonk, BillionMail, Postal, Keila | None fits; keep our sequencer |
| Mail delivery | One Gmail alias; many paid mailboxes; a self-hosted server at home; a self-hosted server on a rented machine | Self-hosted on a rented machine. A home connection cannot deliver: the owner's address has no reverse DNS name, and receivers distrust home addresses. |
| Tracking tokens per bot | A gateway such as LiteLLM; a tracing product such as Langfuse; one OpenRouter key per bot | One key per bot with a daily limit **(proposal)**: hard caps with no extra service |
| One shared core, or one instance per bot | One process and one database serving every bot, with every record tagged by bot; or one copy of the existing service per bot, each with its own database, plus a small fleet service | One instance per bot **(proposal)**: each bot is truly isolated, its CPU and memory can be measured exactly, and the existing single-bot code needs far less change |

## 6. Bots

### 6.1 What a bot is

A bot is the unit the owner creates, starts, pauses and watches. At most five exist at once. Each has:

| Part | What it holds |
|---|---|
| **Job** | A short name in the owner's words ("Clients for the accounting firm", "Promote the invoicing app") |
| **Goal** | What counts as success, one of: `book_calls` (a lead agrees to talk), `get_signups` (a lead says they tried or bought the thing), `grow_audience` (posts and engagement only, no cold email) **(proposal)** |
| **Brief** | In the owner's words: what is offered, to whom, where, what proof exists, what must never be said |
| **Identity** | Who the bot speaks as: name, business, address, booking link, services, prices, past work, tone. This is version 1's owner profile, now one per bot. |
| **Strategy** | One section per channel (§7) |
| **Channels** | Which of email and the social networks it may use |
| **Senders** | Its pool of mailboxes (§9) |
| **Environment** | Its browser and logged-in accounts: its own, or shared with another bot (§11.3) |
| **Limits** | Daily caps per channel, countries, and a daily model budget |
| **State** | `draft`, `planning`, `ready`, `running`, `paused`, `stopped` |

Version 1's single bot becomes bot 1 on upgrade: its database moves into bot 1's volume unchanged, and its do-not-contact entries are copied to the fleet's shared list.

### 6.2 Life of a bot

1. The owner creates a bot, names its job, picks its goal and writes the brief and identity.
2. The bot proposes a strategy, or the owner writes one (§7). State `planning`.
3. The owner approves the strategy. State `ready`. Approval creates the bot's campaigns and schedules.
4. The owner starts it. State `running`. It hunts, drafts, sends within its limits, and queues what needs the owner.
5. The owner can pause, resume, re-plan or stop it at any time. Stopping keeps its history.

### 6.3 What belongs to a bot and what is shared

- **Per bot:** its own database holding leads, campaigns, messages, approvals, the action log, model calls and settings; its own budget and senders.
- **Shared by the fleet,** held by the fleet service and checked by every bot before it sends:
  - **the do-not-contact list.** A stop request to one bot stops every bot.
  - **the contact register (proposal).** The first bot to contact a person or business holds it. Other bots skip that lead until 30 days after the holder's last message to it, and for good if the lead replied to the holder.
- If the fleet service cannot be reached, a bot does not send.

**How the goal changes a bot (proposal).** The pipeline and the email and social motions are the same for every bot. The goal changes three things: what the strategist plans for, what the last pipeline stage is called and how it is reached (`book_calls`: a call is booked; `get_signups`: the owner marks the lead as signed up, since nothing tracks links), and which channels are on by default (`grow_audience` has no cold email).

## 7. Strategy

The strategy is a document per bot with one section per channel. Nothing runs from a section the owner has not approved.

| In each channel section | Example |
|---|---|
| Who to reach | "Dental and physio clinics with 2–15 staff in Texas" |
| Where to find them | Map categories and places; search phrases; pages to read |
| What makes a lead a fit | The evidence to look for on the lead's own site |
| The angle | What to open with; one or two variants |
| The cadence | Sequence steps and days; posts per week; replies per day |
| Daily volume | Within the bot's caps |
| When to stop | Reply, stop request, no fit |
| How success is judged | Positive replies per 100 contacted |

Three ways to get one, freely mixed:

1. **The bot proposes.** A stronger model writes each section from the brief and identity. It may use only what the brief and identity state, and lists anything it needed and did not have.
2. **The owner edits** any section.
3. **The owner dictates**, writing a section from nothing, or pasting a strategy in plain words for the bot to file into sections for review.

Strategies are versioned. Once a week the bot compares results with the strategy and **suggests** changes; the owner applies them. A bot never changes its own strategy.

When a new version is approved, sequences already approved finish as they were approved; new leads use the new version; and any campaign whose angle or sequence changed starts again at "review all" (§10).

## 8. Finding leads in any niche

Version 1 finds businesses in map data and checks their websites for faults, which only suits a bot selling website work. Version 2 generalises it.

| Source | Software | Finds |
|---|---|---|
| Map data | OpenStreetMap, as now | Local businesses by category and place |
| Web search | SearXNG, self-hosted | Company sites and directory pages for the strategy's search phrases |
| Page reading | Crawl4AI, self-hosted | Turns a directory or listing page into a list of businesses, and a lead's own site into facts about it |

Open datasets come first **(proposal)**: besides OpenStreetMap, the Overture Maps places dataset is a candidate for local businesses with websites, to be confirmed. Web search and directory pages are used only where the service's terms allow automated access, and at a low rate; the mainstream search engines and most business directories do not allow it. For niches that are not local businesses, the supply of leads from permitted sources is unknown, so **R4 begins by measuring it** for the owner's first non-website brief before anything else is built.

- **Evidence replaces the website check as the general rule.** Each piece of evidence is stored as a quotation from the lead's own site with the page it came from. A lead has a few of these, bearing on the brief (what they do, who they serve, a visible gap). The website check stays as one kind of evidence, used when the offer is about websites.
- Scoring judges fit against the bot's brief, with the evidence shown.
- **Contact addresses still come only from what the business publishes on its own site.** No guessing, no purchased lists.
- Each source follows the usage policy of the service behind it.

At 300 emails a day the supply of good leads becomes the limit, not the sending. The fleet screen shows each bot's lead supply against its sending capacity.

## 9. Email in volume

### 9.1 The sending pool

Volume comes from many mailboxes each sending a little, never from one mailbox sending a lot.

- Each bot has a **pool of mailboxes**. Any mailbox that speaks IMAP and SMTP can join, including the existing Gmail alias.
- Each mailbox has its own daily cap, its own warm-up ramp and its own health record. Version 1's cap, ramp and pacing rules apply per mailbox.
- The bot spreads new sequences across its healthy mailboxes. A lead's whole conversation stays on the mailbox that started it.
- Replies are read from every mailbox in the pool.

Planning figures **(proposal)**: a warmed-up mailbox sends 30 new contacts a day, plus follow-ups; a new one starts at 5 and reaches 30 over 21 days. About 300 a day therefore needs about 10 warmed-up mailboxes across the fleet.

### 9.2 The owner's mail server

- An open-source mail server runs on the rented machine and hosts the mailboxes. **Stalwart is the proposed choice**; its licence, memory needs and management interface are confirmed before any task depends on it.
- **One domain per bot identity to begin with (proposal)**, with 3 to 5 mailboxes each. Different businesses must not share a sending domain. More domains are added as a bot's volume grows.
- Each domain needs its DNS records in place: MX, SPF, DKIM, DMARC, and a reverse name for the server's address.
- **Preflight:** a mailbox may not send until the dashboard has checked those records and a test message to the owner has passed. The result is shown per domain.
- **Server-wide ramp (proposal):** because every mailbox shares one address, total sends from the server also start low and rise over about six weeks, whatever the individual mailboxes would allow.
- The bots reach the server the same way they reach Gmail, over SMTP and IMAP with a password per mailbox. Nothing on the server is specific to this product.
- Setting up the server is the owner's step, from a runbook with a ready-made configuration. No agent or worker ever logs in to it.

### 9.3 Mailbox health

A mailbox pauses itself, and the owner is told, when over the last 7 days **(proposal)**:

- at least 5 of its sends bounced and they are more than 5% of its sends; or
- at least 5 people asked it to stop and they are more than 3% of those it contacted; or
- any receiving server refused its mail as spam or blocklisted.

The minimum counts stop a new mailbox, which contacts only a few dozen people a week, from pausing on one bounce. A pause for stop requests also returns that bot's campaigns to "review all", because it points at the message; a pause for bounces does not, because it points at the addresses.

A refusal that names the server's address pauses every mailbox on the server. Paused mailboxes resume only by the owner's action.

What the bots can see of delivery is limited to what arrives by IMAP: replies and bounce messages. Two more checks cover the gap **(proposal)**: once a day each bot's instance looks the server's address up on the public blocklists, and, if the chosen mail server offers a read-only status interface, the fleet screen shows its queue length and deferred mail. No agent logs in to the server.

### 9.4 What does not change

Cold email goes only to countries whose rule allows it: today `on` for the United States and Ireland, published addresses only for Canada, Australia and New Zealand, and off elsewhere ([email-rules.md](./compliance/email-rules.md)). Every email is plain text, carries the bot's identity and the opt-out line, and is built on stored facts.

## 10. Approval at volume

Approving 300 sequences a day by hand is not possible in the 20 minutes a day version 1 promised. Version 2 lets a campaign earn the right to send on its own **(proposal)**:

| Level | What happens | When |
|---|---|---|
| **Review all** | Every sequence waits for approval, as in version 1 | Every new campaign, and after any strategy change |
| **Trusted** | A sequence that passes every code check sends without waiting. One in ten is shown to the owner afterwards as a spot check. | After 20 sequences in a row were approved without an edit |
| **Back to review all** | Automatic | When a spot check is edited or rejected, when a mailbox pauses for health, or when the owner says so |

- **The checks a trusted draft must pass:**
  1. the code checks from version 1 (links, prices, placeholders, length, markup);
  2. the drafting model reported no missing facts;
  3. a second, separate model pass matches every factual statement in the draft to a stored piece of evidence or a line of the bot's identity, and finds none unmatched.

  A draft that fails any of these waits for the owner, at any level. Check 3 is a model's judgement, not a proof, which is why spot checks stay.
- **Replies to a lead always wait for the owner.** A live conversation is the owner's voice.
- Social comments and direct messages always wait for the owner in version 2.

## 11. Social channels

### 11.1 Publishing

Posts go out through **Postiz**, an open-source publisher, on networks whose official interface is free: Bluesky and Mastodon at once, LinkedIn personal posting, and the Meta networks after their app review. X charges per post and is left out unless the owner chooses to pay. Posts are drafted in weekly batches for one approval sitting, as in version 1.

Postiz is the heaviest part of the stack (it brings its own database, cache and workflow engine), so it arrives in its own release and stays optional per installation.

### 11.2 Everything else

Finding posts to answer, commenting and messaging go through a real browser signed in as the owner, as planned in version 1, with the same rules: low caps, contact only after a signal, stop on any challenge, approval before anything is sent. Every network's terms forbid this and an account can be banned for it; the owner accepts that risk per network when enabling it.

### 11.3 Environments

- An **environment** is one headless Chromium in its own container with its own saved profile and logged-in accounts. Nothing is drawn on the Mac's screen.
- The owner signs in once per network through a remote view of that browser inside the dashboard. The bot never sees or stores a password.
- A bot uses **its own environment**, or **shares** another bot's. Bots sharing an environment take turns; two never drive one account at once, and their actions count against one set of caps for that account.
- If a site asks for a login, a verification or shows a warning, that environment stops for that network and the owner is alerted.
- Every environment reaches the internet through the Mac's own connection.

## 12. Running it

- **Docker Compose on OrbStack.** The design uses nothing specific to OrbStack, so another runtime works unchanged.
- **Containers on the Mac:**

  | Container | Role | Arrives |
  |---|---|---|
  | `fleet` | The main screen, the bot register, the shared do-not-contact list and contact register, and resource sampling | R2 |
  | `bot-1` … `bot-5` | One copy of the Go service per bot: its jobs, its safety guard, its own dashboard screens and its own database | R2 |
  | `searxng` | Web search for lead hunting | R4 |
  | `crawl4ai` | Page reading for lead hunting | R4 |
  | `postiz` and its services | Social publishing | R5 |
  | `browser-<name>` | One per environment | R6 |

- **On the rented server:** the mail server only.
- **One instance and one database per bot.** Each bot container keeps its own SQLite database in its own volume, copied to a backup file every night with seven copies kept **(proposal)**. The fleet service keeps a small database of its own for the shared lists and the resource history.
- The fleet service starts and stops bot containers and reads their CPU, memory and network use through the Docker interface, limited to those operations.
- **Background only.** The stack starts when the Mac starts, runs with no window, and survives sleep: on wake each schedule runs once and sending resumes at the normal pace, as in version 1.
- **Secrets** stay in one file per bot on the Mac, readable by that bot's container only: its OpenRouter key and one password per mailbox.
- **Alerts** appear in the dashboard, and urgent ones (a lead asks for a call, a mailbox or environment stops, a budget is reached) are also emailed to an address the owner chooses **(proposal)**, since a container cannot raise a macOS notification.

## 13. The fleet screen

The main screen answers: *is every bot alive, what did each one get done, what is each one costing, and what needs me?*

### 13.1 Per bot

| Group | Shown |
|---|---|
| State | Name, job, state, running since, last error |
| Today's work | Leads found, emails sent against today's capacity, posts and comments, replies received, positive replies |
| Needs you | Drafts to approve, replies to answer, spot checks, anything stopped |
| Tokens and cost | Tokens in and out today, cost today against the bot's budget, cost over 30 days, cost per positive reply |
| Resources | CPU, memory and network of the bot's own container and its environment container, now and over 24 hours |
| Senders | Mailboxes healthy, ramping and paused |
| Lead supply | Qualified leads waiting, against tomorrow's sending capacity |

### 13.2 Fleet and host

- Totals across bots for today and 30 days.
- One "Needs you" list across all bots, most urgent first.
- **Host:** CPU, memory and disk used by the whole stack and by each container; the mail server's reachability and each domain's DNS check.
- **Attribution:** a bot's resource figures are its own container plus its environment container. A shared environment is shown once, under the bots that share it. Shared services (search, page reading, publishing, the fleet service) are listed separately.

### 13.3 The rest of the dashboard

Every version 1 screen (Approvals, Inbox, Leads, Campaigns, Channels, Costs, System, Settings) stays and is served by each bot's own instance, reached through the fleet screen with a bot switcher. The fleet's "Needs you" list gathers approvals and replies from every bot. New per-bot screens: Brief and identity, Strategy, Senders, Environment.

Resource samples are taken every 15 seconds and kept for 7 days. The design follows the existing visual style; the new screens are designed before they are built.

## 14. Model use

- One OpenRouter key per bot, each with its own daily limit, so a bot that reaches its budget stops drafting without affecting the others.
- Every call is logged with its bot, as now with its job, model, tokens and cost.
- Drafting 300 sequences a day costs far more than version 1's 20. The cost per bot per day is shown against its budget from the first day, and the default budget per bot is set by the owner when the bot is created.

## 15. Open-source software adopted

Each is confirmed (licence, upkeep, memory, interface) before a task depends on it.

| Software | Role | Why not build it |
|---|---|---|
| Stalwart, or another open-source mail server | The owner's mail server | Mail delivery is a specialist job |
| SearXNG | Web search | Searches many engines with no account or key |
| Crawl4AI | Page reading | Handles modern pages and returns clean text |
| Postiz | Social publishing | Maintains the official integrations for many networks |
| Chromium with an open-source automation layer | Browser channels | The only free route for most social actions |

Looked at and left out: Mautic, listmonk, BillionMail, Postal and Keila (bulk mail, not one-to-one sequences); Twenty and Chatwoot (heavy, and a second copy of our data); Hermes Agent, OpenClaw and n8n (§5); LiteLLM and Langfuse (a key per bot does the job).

## 16. Releases

These replace version 1's releases 2 to 4.

| Release | Contents | Done when |
|---|---|---|
| **R2. The fleet** | The service in a container, one per bot; the fleet service with the bot register, shared do-not-contact list and contact register; identity, goal, limits and budget per bot; the fleet screen with tokens, cost and resources; version 1's data becomes bot 1 | Two bots run side by side in their own containers, a stop request to one stops the other, and the fleet screen shows each one's work, cost, CPU and memory |
| **R3. Email in volume** | The sending pool; per-mailbox caps, ramp and health; the mail-server runbook and preflight; trusted campaigns and spot checks | One bot sends through three mailboxes on the owner's server, and a mailbox that crosses a health limit pauses alone |
| **R4. Any niche, with a strategy** | A measurement of lead supply from permitted sources for a non-website brief; brief to strategy; owner editing and dictation; web search and page reading as lead sources; evidence-based scoring and drafting | A bot with a brief unrelated to websites produces an approved strategy and qualified leads with evidence |
| **R5. Social publishing** | Postiz; weekly post batches; per-network setup | A bot publishes an approved post to two networks |
| **R6. Browser channels** | Environments in containers with remote sign-in; sharing and turn-taking; LinkedIn first, then others | Two bots share one environment without acting at the same time |
| **R7. Improvement tools** | Campaign comparison, experiments, draft quality, weekly strategy suggestions | The owner applies a suggested strategy change from evidence |

Each release is planned and built separately.

## 17. Risks

| Risk | Handling |
|---|---|
| The mail server's one address is blocklisted, stopping all email | Server-wide ramp, per-mailbox health pauses, a pause of the whole server on a refusal that names it. The existing Gmail alias stays in a pool as a fallback. The risk is reduced, not removed. |
| Volume brings more complaints, and more legal exposure | Country rules unchanged; opt-out in every email; the fleet-wide do-not-contact list; one bot per person. This is not legal advice. |
| Trusted campaigns send something wrong at scale | Code checks on every draft, spot checks, automatic return to review, replies never automatic |
| Not enough good leads to fill 300 a day, especially outside local businesses | R4 measures supply before building on it; lead supply shown against capacity; sending drops to match supply instead of lowering the bar |
| Model cost grows with volume | A hard daily limit per bot; cheap model for sorting, stronger for writing; cost per positive reply on the fleet screen |
| Five browsers leave through one home connection | Low caps per account; shared caps for shared accounts; stop on challenge |
| The Linux VM hangs after sleep or a network drop | The stack restarts itself; the fleet screen shows gaps in uptime; nothing sends a backlog in a burst |
| Postiz and several browsers use a lot of memory | Each is optional and arrives in its own release; the fleet screen shows memory per container |
| OrbStack's free tier may not cover business use | The owner checks its terms; the stack runs unchanged on a free runtime |

## 18. Inputs needed from the owner

**Before R3:**

- A rented Linux server with a fixed IPv4 address, at least 2 GB of memory, outbound port 25 allowed, and a reverse DNS name the owner can set.
- One domain for each bot that will send email, used for nothing else.
- An address to receive urgent alerts.

**Before each bot starts:**

- Its brief and identity.
- Its daily model budget, and an OpenRouter key for it.
- Which existing mailboxes or accounts, if any, it may use.
