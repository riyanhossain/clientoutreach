# Client Outreach Bot — PRD

Date: 2026-11-15
Status: Approved by the owner, 2026-11-15. Implementation plan: [docs/tasks/README.md](./tasks/README.md)

Items marked **(proposal)** are calls made by the author, not decisions the owner has confirmed.

## 1. Intent

The owner is a solo software engineer selling web and mobile app development. Finding clients by hand takes time away from paid work and happens inconsistently. This product is a personal bot that runs on the owner's computer and does the outreach work every day: it finds potential clients, contacts them by cold email and social media, replies to their messages, posts and comments to build credibility, and records everything it does so the owner can see what works and improve it.

The only running cost allowed is the language model. Everything else must be free.

## 2. Goals, non-goals, anti-goals

### Goals

1. Produce a steady flow of real conversations with people who might hire the owner.
2. Keep the owner's daily effort small: review drafts, answer hot leads, take calls.
3. Make every bot action visible and measurable, so the owner can tell which segment, channel, and message is working and change the ones that are not.
4. Run unattended on one computer as a single small program.
5. Cost nothing beyond model usage, and keep model usage low.

### Success measures (proposal)

Measured by the dashboard, reviewed at week 8 after the first channel goes live:

| Measure | Target |
|---|---|
| New two-way conversations with qualified leads | 5 per week |
| Owner time spent on the bot | Under 20 minutes per day |
| Model spend | Under $10 per month |
| Account restrictions or bans | Zero |
| Messages sent to someone on the do-not-contact list | Zero |

These targets are starting hypotheses. There is no baseline yet; the first four weeks of data should be used to reset them.

### Non-goals

- Multiple users, teams, or client accounts.
- Cloud hosting. The design should not block a later move, but nothing is built for it now.
- Paid lead databases, email-finding services, paid platform APIs, or proxies.
- A full CRM. The bot tracks leads up to "call booked" and "won/lost"; project delivery is out of scope.
- A desktop app window. The interface is a web page served locally.

### Anti-goals

These would make the product a failure even if it works technically:

- **An account gets banned.** The owner's real social accounts and mailbox are worth more than any lead.
- **The bot says something untrue or embarrassing** in the owner's name, such as inventing past clients, prices, or skills.
- **Someone who asked to be left alone is contacted again.**
- **The bot stops working and the owner does not notice.**
- **Volume over relevance.** Mass identical messages are spam, get accounts flagged, and do not win web development clients.

## 3. Constraints

- Runs locally on the owner's Mac, started automatically at login and kept running.
- Zero cost apart from the model. As of November 2026 this rules out official APIs for most social platforms (X is pay-per-call, Reddit and LinkedIn require approval that a personal project will not get, Meta requires app review and business verification). Social channels are therefore driven through a real browser.
- Model access through OpenRouter, using cheap models where quality allows.
- Small footprint: one program file, one database file.
- The owner is the only operator and is a professional developer.

## 4. Approaches considered

| Approach | Trade-off | Outcome |
|---|---|---|
| Build on Hermes or OpenClaw | Ready-made chat and scheduling, but both are personal-assistant frameworks. Lead storage, per-channel limits, approvals and the action log would all have to be built on top. | Rejected |
| Host on Cloudflare free plan | Always on without the PC. Cannot drive logged-in social accounts (10 browser minutes per day, datacenter addresses) and cannot send email on the free plan. | Rejected once the owner asked for every social channel at zero cost |
| Desktop app (Electron or similar) | Native window and tray icon. Bundles a second browser engine and adds size for no functional gain, since the bot must run with no window open. | Rejected |
| **Local Go service with a web dashboard** | One small binary, low memory, easy to move to a server later. Browser automation tooling is good but less mature than in TypeScript. | **Chosen by the owner** |
| Same design in TypeScript | Best browser automation tooling; larger footprint. | Not chosen; owner prioritised size and efficiency |
| Same design in Rust | Smallest footprint; slower to build and thinner browser tooling. Gain is not noticeable next to Chrome's memory use. | Not chosen |

## 5. Outreach strategy (proposal)

The strategy is three motions that feed each other. All volumes are deliberately low; relevance does the work.

### 5.1 Who to target

| Segment | Who | How the bot recognises them | Offer |
|---|---|---|---|
| A. Businesses with a weak website | Small and local businesses whose site is slow, broken on phones, insecure, or visibly outdated | Automated check of the business's public site finds a specific, verifiable problem | Fix or rebuild, opened with the specific problem found |
| B. People asking for a developer | Founders and business owners who post that they need a website, app, or developer | Public posts matching intent phrases such as "looking for a web developer" or "need someone to build" | Direct, helpful answer to their post, then a conversation |
| C. Agencies needing extra capacity | Design and marketing agencies that sell websites but have few developers | Agency sites and profiles listing web design without an in-house engineering team | White-label development partnership |

Segment A starts in release 1, by email. Segment B starts in release 2, with the first browser channels. Segment C follows once the first two produce data.

**Target markets (owner's decision):** USA, Canada, Australia, New Zealand, and the major European economies and IT-services markets, 35 countries in all. All outreach is written in English for now (proposal).

The EU has 27 members, so the list also includes the United Kingdom, Switzerland, Norway and Iceland, which are large or wealthy European markets outside it. The grouping into tiers is the author's proposal, based on market size and how well English-language outreach works there; it is not a measured ranking.

| Tier | Countries | How to work them |
|---|---|---|
| 1. Start here (12) | USA, Canada, Australia, New Zealand, United Kingdom, Ireland, Netherlands, Sweden, Denmark, Norway, Finland, Switzerland | All segments. Large or high-spending markets where English outreach is normal. |
| 2. Large, non-English (9) | Germany, France, Italy, Spain, Belgium, Austria, Poland, Portugal, Luxembourg | Segments B and C first: founders, startups and agencies who post and work in English. Segment A (local small businesses) waits until outreach can be written in the local language. |
| 3. Smaller markets (14) | Czechia, Romania, Greece, Hungary, Slovakia, Bulgaria, Croatia, Slovenia, Lithuania, Latvia, Estonia, Cyprus, Malta, Iceland | Same as tier 2, added once tiers 1 and 2 produce data. |

The country list and tiers are settings the owner can edit.

Cold email rules differ between these markets, so each country has its own email mode (proposal; this is the author's understanding, not legal advice, and was not checked against primary sources):

| Market | Cold email mode at launch | Reason |
|---|---|---|
| USA | On | Opt-out rules: allowed with real identity and a working opt-out |
| Canada, Australia, New Zealand | On, limited to addresses the business itself publishes, with a message relevant to that business | These countries require consent, but treat a published business address as implied consent for relevant messages |
| All 31 European countries | Off until that country's rule has been checked against an official source | Rules vary by country. Some, such as Germany, require consent beforehand. Others allow email to companies but not to sole traders, which matters because many Segment A businesses are sole traders. |

Each country's email mode is one of: `on`, `published business addresses only`, `companies only`, or `off`. Checking each European country's rule and setting its mode is a task in release 1, done in tier order. Until then, European leads are reached through the social motions, which respond to people's own posts.

Each segment runs as a **campaign**: a named combination of segment, lead source, channel, message sequence, and daily cap. Campaigns are the unit the dashboard compares.

### 5.2 Motion 1: answer people who are already asking

The bot watches public posts for intent phrases, scores each for fit, and drafts a short public reply that actually answers the question. A direct message is drafted only if the person responds or their post invites contact. This is the highest-converting motion and the lowest risk, because the bot is responding, not interrupting.

Speed matters here: a reply within the first hours of a post is worth far more than one the next day.

### 5.3 Motion 2: cold email built on a real observation

For Segment A, the bot checks a business's public site, records concrete findings, and finds a contact address published on that site. It then runs a three-step sequence:

| Step | Timing | Content |
|---|---|---|
| 1 | Day 0 | One specific observation about their site, why it costs them customers, a one-line offer. Under 90 words, plain text. |
| 2 | Day 4 | One additional useful finding or a relevant example of the owner's work. |
| 3 | Day 10 | Short closing note; no further contact unless they reply. |

Rules:

- All three steps are drafted and approved together as one item. Steps 2 and 3 then send on schedule without a second approval (proposal).
- Any reply stops the sequence immediately.
- Every email carries a plain opt-out line and the owner's real name and business address.
- No tracking pixels and no link tracking. A local-only bot cannot receive them, and they hurt deliverability. **Reply rate is the metric, not open rate.**
- Sending starts at 5 new contacts per day and ramps to 20 over three weeks, to protect the mailbox's reputation.
- Contact addresses come only from what the business publishes. The bot does not guess address patterns.

### 5.4 Motion 3: credibility content

Cold messages work better when the sender's profile shows real work. The bot drafts and schedules posts and makes relevant comments on posts by people in the target segments.

| Content type | Purpose |
|---|---|
| Short teardown of a common website problem and its fix | Shows skill; reusable as cold-email material |
| Before/after or case note from the owner's real projects | Proof |
| Practical tip for business owners (speed, mobile, booking flows) | Reach among Segment A |
| Build notes from current work | Reach among Segment B |

Proposed cadence: 3 posts per week on each primary channel and up to 10 comments per day across channels. Posts are drafted in weekly batches for one approval sitting.

### 5.5 Direct messages

Direct messages go only to people with a prior signal: they posted intent, replied to the owner's comment, engaged with the owner's post, or accepted a connection. There is no cold mass messaging.

LinkedIn connection requests follow the same rule (proposal): they go only to people who posted intent or engaged with the owner's posts or comments, carry a short note naming that signal, and pass through approval like any other outbound item.

### 5.6 Handling replies

Every incoming email and message is classified:

| Class | Bot action |
|---|---|
| Interested / asks for a call | Notify the owner at once, draft a reply with the booking link |
| Question | Draft an answer from the owner profile; escalate if the answer is not in it |
| Not now | Draft a polite acknowledgement, schedule one follow-up in 60 days |
| Not interested | Stop all contact, no reply |
| Asks to stop | Add to the do-not-contact list permanently |
| Out-of-office, bounce, spam | Record; pause or stop as appropriate |

Scope of reading (proposal): the bot reads and classifies only conversations it started or that involve a lead it is tracking. Other mail and messages in the owner's accounts are never sent to the model.

The owner keeps using the same mailbox and accounts by hand. Before every send, the bot re-reads the conversation. If it contains a message from the owner that the bot did not send, the bot treats the lead as handled by the owner: it stops the sequence, records the manual message, and leaves the next step to the owner. Manual activity outside tracked conversations is not counted against caps; the caps are set low partly for this reason.

### 5.7 What the bot may say

The owner maintains an **owner profile**: services, technologies, real portfolio items, price ranges, availability, booking link, tone examples. The bot may state facts only from this profile and from what it observed about the lead. When a message needs a fact it does not have, it escalates to the owner.

### 5.8 Default daily caps (proposal)

All caps are settings. Actions are spread across the owner's working hours with irregular gaps.

| Channel | Cap per day |
|---|---|
| Email | 20 new contacts after ramp-up, plus follow-ups |
| LinkedIn | 10 connection requests, 15 messages, 10 comments |
| X | 10 replies, 5 messages |
| Reddit | 5 comments, value-first, no links unless asked |
| Facebook, Instagram | 5 comments and 5 messages each |

## 6. Product requirements

### 6.1 Lead hunting

- Lead sources are pluggable and arrive by release:
  - Release 1: business listings from open map data, followed by a site check (Segment A).
  - Release 2: intent-phrase searches on LinkedIn and X, and the monthly Hacker News freelancer thread (Segment B). Hacker News posters are contacted by email, and only at an address they put in their post.
  - Release 3: intent-phrase searches on each channel added.
- The site check records concrete findings: no HTTPS, not usable on a phone, slow load, broken links or images, outdated footer year, obviously outdated platform.
- Each lead gets a fit score from 0 to 100 with a written reason. The reason is stored and shown.
- Leads are de-duplicated across sources and channels, so one person or business is one lead.
- The owner can add leads by hand and by CSV import.

### 6.2 Lead pipeline

Stages: `found → qualified → contacted → replied → positive → call_booked → won | lost`, plus `disqualified` and `do_not_contact`. Every stage change is recorded with time and cause. The owner can move a lead by hand.

### 6.3 Drafting and approval

- The bot drafts every outbound item: emails, replies, comments, messages, posts.
- **Default is approve-before-send for everything outbound (proposal).** Reading, hunting, scoring and drafting are always automatic.
- Each action type on each channel has its own switch to change from approval to automatic. The intent is that the owner turns on automation for an action type once the dashboard shows its drafts are being approved unchanged.
- In the approval queue the owner can approve, edit then approve, reject with a reason, or snooze. Edits and rejection reasons are stored; they are the main quality signal.
- Most drafts wait for the owner's daily sitting. Two kinds are time-sensitive and raise a desktop notification as soon as they are ready (proposal): replies to fresh intent posts, and replies to interested leads.
- The dashboard is reachable only from the owner's computer. Approving from a phone is out of scope for now (proposal).

### 6.4 Channels

Every channel implements the same set of operations: find leads, publish a post, comment or reply, send a direct message, fetch new replies and messages, and report its own health. A channel can be switched off without affecting the others.

| Channel | Method | Release |
|---|---|---|
| Email | The owner's Gmail mailbox over IMAP and SMTP with an app password, sending from a dedicated alias address (mailbox and alias are the owner's decision; the connection method is a proposal and needs no cloud project) | 1 |
| LinkedIn | Browser | 2 |
| X | Browser | 2 |
| Reddit | Browser | 3 |
| Facebook | Browser | 3 |
| Instagram | Browser | 3 |
| Others (Threads, Bluesky, Mastodon, and so on) | To be decided per channel | Later |

Browser channels:

- Drive the Chrome already installed on the computer, using a separate profile reserved for the bot.
- The owner logs in to each site by hand once. The bot never stores or types passwords.
- If a site shows a login prompt, a verification challenge, a captcha, or a warning about unusual activity, the bot **stops that channel and alerts the owner**. It does not try to solve or get around it.
- No fingerprint spoofing, proxy rotation, or multiple accounts.
- No throwaway test accounts (proposal). Browser channels are developed against saved copies of pages, then run read-only on the owner's account, then given very small live runs before caps are raised to their defaults.

Email details:

- The alias is the bot's only address. The bot sends from it and reads only mail addressed to it, which keeps the rest of the owner's inbox out of the bot's reach.
- A Gmail app password requires 2-Step Verification on the account. If app passwords turn out to be unavailable on the account, the email channel uses Google's sign-in flow instead.
- The owner creates the alias and the app password during release 1 setup; the build does not depend on them until the first live send.

### 6.5 Safety rules enforced in code

- Daily caps per channel and per action type, checked before every send.
- The do-not-contact list is checked before every send on every channel.
- Reach of an opt-out (proposal): it covers the person on every channel. For a business lead it also covers the whole business and its email domain. When the bot cannot tell whether a lead is the same person or business as an opted-out one, it blocks the send and asks the owner to decide.
- A daily model budget; when reached, drafting pauses and the dashboard says so.
- A global pause switch that stops all outbound actions at once.
- No message is sent twice. Sends are recorded before and after, so a crash mid-send is resolved by inspection, not by resending.

### 6.6 Model usage

- All model calls go through OpenRouter. The model is a setting per task.
- Two tiers: a cheap model for scoring, classifying and extracting; a stronger model for text a lead will read. Specific models are chosen during the build by testing on real examples.
- Every call is logged with task, model, prompt version, tokens, cost, duration, and the lead it concerned.
- Prompts are versioned, so the dashboard can compare outcomes between versions.

## 7. Observability dashboard

The dashboard exists to answer three questions: *Is the bot working right now? Is the outreach working? What should I change?*

It is served at a local address and opened in a normal browser.

### 7.1 The action log

Everything the dashboard shows comes from one append-only log. Each row records: time, campaign, channel, action type, lead, message variant, prompt version, model, result (success, failed, skipped and why), duration, and cost. No bot action happens without a row.

### 7.2 Screens

| Screen | Shows | Question answered |
|---|---|---|
| Overview | Funnel with conversion between stages, items needing the owner, channel status, spend today | Anything I need to do? |
| Approvals | Drafts awaiting a decision, with the lead's context beside each | — |
| Inbox | Incoming replies with their class and drafted response; hot leads first | — |
| Leads | Searchable list; each lead has a full timeline of every action, message, score and reason | Why did the bot do that? |
| Campaigns | Funnel per campaign, segment, and channel, side by side | Which segment and channel deserve more volume? |
| Experiments | Message variants compared on reply rate and positive-reply rate, with sample sizes | Which wording works? |
| Draft quality | Share of drafts approved unchanged, edited, or rejected, per action type and prompt version; common rejection reasons | Which prompts need work, and which are safe to automate? |
| Channels | Per channel: logged in or not, last success, errors, today's count against cap, stop reasons | Is anything broken? |
| Costs | Spend by day, task and model; cost per qualified lead and per positive reply | Is the model money well spent? |
| System | Job queue, failures and retries, last run of each worker, uptime | Is the bot alive? |

### 7.3 Overview sketch

Numbers are illustrative.

```
 Overview | Approvals (7) | Inbox (3) | Leads | Campaigns | Experiments | Quality | Channels | Costs | System

 Last 7 days
 Found 412 -> Qualified 96 -> Contacted 61 -> Replied 9 -> Positive 4 -> Calls 2
            23%            64%             15%          44%           50%

 Needs you:  7 drafts to approve   3 replies waiting   1 channel stopped

 Channel     Contacted  Replied  Positive   Status              Today
 Email           38        5        2       OK                  18 / 20
 LinkedIn        15        3        2       OK                   9 / 10
 X                8        1        0       STOPPED: login       0 / 10

 Model spend today  $0.14 of $1.00 cap
```

### 7.4 The improvement loop

- Every outbound message is stamped with campaign, variant, prompt version and model, so outcomes can be traced to causes.
- A **variant** is a named message angle written by the owner as a short brief, for example "lead with page speed" against "lead with the phone layout". The model writes each message from the brief. A **prompt version** is the version of the instructions wrapped around that brief. Each campaign starts with one variant called `default`; when a campaign has more than one, leads are assigned at random (proposal).
- A weekly review, generated from the log, lists what improved, what declined, and specific suggested changes. The owner applies changes; the bot does not change its own strategy.
- Comparisons always show sample size. With volumes this low, the dashboard must not present a difference of a few replies as a finding.
- Fit-score calibration: reply rate by score band, to show whether high scores actually predict replies.

### 7.5 Alerts

The owner is alerted when a hot lead replies, a channel stops, the bot has not run for a set period, or the model budget is reached. Alerts appear on the dashboard and as a desktop notification.

## 8. Technical shape

Decided by the owner:

- Written in Go, shipped as one binary.
- Runs locally; interface is a web dashboard served by the same binary.
- SQLite database in one file.
- Social channels through the browser; model through OpenRouter.

Left to the builder:

- Go libraries for browser control, SQLite, and IMAP/SMTP.
- Dashboard front-end approach, provided it is embedded in the binary and needs no separate runtime.
- Database schema, job queue design, and scheduling.
- How the service is installed to start at login on macOS.
- Exact prompts, and which OpenRouter models fill the two tiers.

## 9. Releases

| Release | Contents | Done when |
|---|---|---|
| 0. Foundation | Binary, database, job runner, action log, model client with cost logging, settings, owner profile, dashboard shell with System and Costs | The bot runs at login and logs a scheduled test job visibly |
| 1. Email outreach | Segment A hunting and site check, scoring, drafting, approval queue, sending, reply detection and classification, follow-ups, do-not-contact, Overview, Approvals, Inbox, Leads | A real lead goes from found to replied with every step visible |
| 2. Browser channels | Browser engine, session and health handling, LinkedIn and X: intent search, comments, messages, scheduled posts; Channels screen | Segment B motion runs daily on both channels within caps |
| 3. More channels | Reddit, Facebook, Instagram | Each channel passes the same checks as release 2 |
| 4. Improvement tools | Campaigns, Experiments, Draft quality, weekly review, automatic-mode switches | The owner can switch one action type to automatic based on dashboard evidence |

Each release is planned and built separately.

## 10. Risks

| Risk | Handling |
|---|---|
| Platform bans. Every social site's terms forbid automation. | Low caps, signal-based contact only, stop on any challenge, approval by default. The risk is reduced, not removed, and the owner accepts it. |
| Site layout changes break a channel | Channels are isolated; health checks detect breakage; the dashboard shows it the same day |
| Cold email damages the mailbox's reputation | Slow ramp-up, plain text, low volume. An alias shares its sending reputation with the main Gmail address and its domain, so spam complaints against the alias also affect the owner's normal mail. A separate sending domain would isolate this but costs roughly $10 a year; it is the author's recommendation, and the choice between it and the free alias is the owner's, to be made at release 1 setup. The build is the same either way. The dashboard shows bounces and stop requests per day so the owner can pause early; Gmail does not report spam complaints to the sender, so those cannot be shown. |
| Email law differs by country. This is not legal advice. | Opt-out and real identity in every email; cold email switched on per country, with the EU off by default; do-not-contact honoured everywhere |
| Cheap models write poor messages | Stronger tier for lead-facing text; approval by default; draft-quality screen |
| The computer is asleep or off | The bot resumes cleanly, never sends a backlog in a burst, and shows gaps in uptime |

## 11. Inputs needed from the owner before release 1

- The owner profile: services, portfolio items, price ranges, availability, booking link, a few messages in the owner's own voice.
- Which cities or regions inside the target markets to start Segment A in.
- The Gmail alias and an app password, created when release 1 reaches its first live send.
- Which social accounts the bot may use.
