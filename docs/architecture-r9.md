# R9 — Solid for the first send

Date: 2026-12-11
Status: **Approved by the owner on 2026-12-11 ("go ahead"),** with decisions 3 and 6 to 9 added the same day. §16 lists the calls the owner still has to check. Tasks CO-182 to CO-199.

This document changes [architecture.md](./architecture.md), [architecture-fleet.md](./architecture-fleet.md) and [architecture-web.md](./architecture-web.md) for release R9. Where they differ, this one wins. Anything they say that is not changed here still holds. Every finding below was checked against the code on `main` at `52e8f08`.

## 1. Intent

R8 is live on the owner's VPS, and no real email has been sent yet. The owner's brief for R9: "make it a solid app, don't extend/add too much features, a working solid app that will be useful". Their priorities are a low bounce rate, no bans, and good lead filtering.

So R9 adds no channel. It closes the gaps an audit of the code found between "the tests pass" and "safe to send to strangers", and it writes down how the owner's mail is set up. The audit sorted its findings into P0 (before the first real send), P1 (soon after) and P2 (later). R9 takes all of P0 and P1 and the cheap part of P2 (§17 lists what is left). On approving it, the owner added three rules: a person presses send by default, 20 a day is an absolute ceiling, and every lead is verified before it is drafted, with web search as one of the signals. The first real send comes after R9's exit check (§15).

## 2. Decisions

Made by the owner (2026-12-11):

1. **One mail server, two domains.** One Stalwart server on the owner's VPS serves the owner's company domain (info@, support@ and employees) and a separate outreach domain. They share one address (§5).
2. **Cold outreach never comes from the company domain.** It always comes from the separate outreach domain.
3. **20 a day is the ceiling, and it is absolute.** "We will send less than 20, and even a human doesn't send over 20." Every message to a lead counts and is held when the day is full: first contacts, follow-ups and replies the owner approved. It stays 20 even after outreach moves to its own server, until the owner raises it in a later release. It is not a setting (§8.2).
4. **The accepted risk.** The address is shared with company mail, and the VPS provider advises against volume to people who have not opted in. The owner accepted both. §5.2 records what to watch, and §5.3 says when outreach moves to its own server.
5. **LinkedIn stays off** in R9. Its hardening is a later release.
6. **Nothing sends without a person, by default.** An agent that finds a good lead only drafts. A person reviews and sends from Outreach (§8.4).
7. **One setting lets an agent send without review:** per agent, off by default, turned on only by the owner, in plain words on the agent's Settings screen (§8.4).
8. **Every lead is researched and verified before it is drafted,** at zero cost, with no login to any network, no LinkedIn scraping and no detection evasion (§6.4).

9. **Web search is part of verification, through a self-hosted SearXNG.** The owner chose it knowing that the engines SearXNG queries do not allow automated queries. That is an accepted risk, inside fixed limits: a small fixed list of engines, at most 3 queries a lead, one search at a time and at least 2 seconds apart, results cached 30 days, and nothing that works around a block (§6.5).

Proposed here (alternatives in §4):

10. **The company domain is refused in code,** not only in the runbook: the safety guard refuses any send from a mailbox at that domain (§8.1).
11. **The provider's limit of 5 messages a minute is held in two places:** a server-wide limit in Stalwart itself, and a 30-second spacing in Outreach (§5.4).
12. **A first email goes only to an address a person reads, at a domain that receives mail.** Both are checked before a draft reaches Approvals, by DNS and a fixed list only (§6).
13. **Code decides how good a verdict can be, and the model can only lower it.** Search is one optional signal: verification never waits on it (§6.4).
14. **Alerts are emailed to the owner through the agent's own mailbox,** through the safety guard (§9.4).
15. **Backups stay inside the data volume:** nightly copies, a copy before each migration, and the do-not-contact list as a file (§9.3).

## 3. Goals, non-goals, anti-goals

**Goals**
- No email leaves without the owner's review, unless the owner turned that on for the agent.
- Never more than 20 messages a day from the server, whoever approved them.
- Only leads verified as real, operating businesses are drafted.
- No first email to a dead domain, a machine address, a wrong desk or a template placeholder.
- Every stop request is honoured, however it arrives, without depending on the model.
- A restart, a bad message, an empty budget or a network fault never stalls the agent silently. The owner hears about it, on a server too.
- The company domain and the server that hosts Outreach are protected from the outreach mail.
- A go-live runbook that matches R8, and a dry run that proves it.

**Non-goals**
- New channels or outreach features. The one new step, verifying a lead, exists to send less and better.
- More mailboxes or more volume. Raising the ceiling of 20 is a later release.
- A restore button. Restoring a backup is a runbook step.
- LinkedIn and the other browser channels.

**Anti-goals**
- SMTP probing or catch-all probing of a recipient's server, and any paid address verifier.
- Warm-up pools, HTML mail, open tracking or link tracking.
- A public one-click unsubscribe endpoint, for now. The `mailto:` form stays.
- Automatic resume after a pause, and settings for the pause thresholds.
- A recipient-time-zone engine, Postgres, a queue service, or more than one user.
- Sending that starts by itself. A campaign never begins sending without review on its own.
- Working around a block by a search engine: no captcha solving, no proxies, no rotating addresses, no disguised user agent, no retry loops.
- A login to any network, scraping a directory or a social network, or fetching any LinkedIn page.
- Search as a way to find new leads. R9 searches only to verify a lead it already has.
- Anything that evades detection, and any switch that turns a guardrail off.

## 4. Approaches considered

**The company domain** (decision 10)

| Approach | Trade-off | Verdict |
|---|---|---|
| The install names the company domain once (`OUTREACH_COMPANY_DOMAIN`), and the guard refuses to send from it | One value, one guard reason, about 30 lines. Nothing in a browser session can remove it. | **Chosen** |
| A runbook rule only | No code. But both domains now live on the server Outreach is pointed at, so a company mailbox would pass the preflight, and adding one is a single form. | Rejected |
| A "company domain" field on a screen | Needs an install-wide settings table (a registry migration), a route and a screen, and makes the guard editable by whoever holds a session. | Rejected |

**The 5-a-minute limit** (decision 11)

| Approach | Trade-off | Verdict |
|---|---|---|
| A limit in Stalwart for everything that leaves, plus a 30-second spacing between one agent's own-server sends | Stalwart is the only place that sees company mail, delivery reports and every agent. A message over its limit waits in its queue; it is not refused. | **Chosen** |
| Send slots handed out by the registry across all agents | A new call in the contract every agent uses, for a case Stalwart's limit already absorbs. | Rejected for now |
| Nothing: 90 seconds per mailbox is enough | It is per mailbox, and every mailbox with a message due sends at the same tick (§5.4). | Rejected |

**Checking a recipient** (decision 12)

| Approach | Trade-off | Verdict |
|---|---|---|
| A DNS lookup for mail servers at enrolment, cached per domain, plus a fixed list of local parts | Free, quiet, and what a careful person would do by hand. It cannot tell whether one mailbox exists. | **Chosen** |
| Asking the recipient's server whether the address exists | Receivers treat it as an attack, and it gets the sending address listed. | Rejected (anti-goal) |
| A paid verifier | Costs money and sends the leads' addresses to a third party. | Rejected (anti-goal) |

**Verifying a lead** (decisions 8, 9 and 13)

| Approach | Trade-off | Verdict |
|---|---|---|
| Read the business's own site, its domain's public record and DNS, in code; the model gives a verdict from those signals | Every source allows it, and it costs one small model call a lead. Alone, it cannot see what other sites say about the business. | **Chosen,** as the part that always runs |
| A self-hosted SearXNG container searching the web for each lead | It adds what other sites say. R4's research (`docs/research/r4-lead-supply.md`, 2026-12-01) found that the mainstream engines it queries forbid automated queries, and R4 dropped search for that. It also costs up to 512 MB. | **Chosen by the owner,** as an accepted risk with fixed limits (§6.5) |
| A keyed search API with a free allowance | Allowed by its terms, but it needs an account with a provider. | Not needed |
| Fetching each linked social profile to see that it exists | The large networks' terms and `robots.txt` forbid automated fetches, and LinkedIn's forbid them outright. | Rejected; the links are recorded, not fetched |

**Sending without review** (decisions 6 and 7)

| Approach | Trade-off | Verdict |
|---|---|---|
| One setting per agent, `send_without_review`, off by default, checked in the one place that approves without the owner | One switch and one gate. The dead `auto_mode` key goes. | **Chosen** |
| Keep `auto_mode`, a switch per channel and action | Nothing reads it today, and a sequence spans two actions (first contact and follow-up), so the switches could disagree. | Rejected |
| Remove trusted sending altogether | Simplest, but the owner asked to keep the option. | Rejected |

**Emailing alerts** (decision 14)

| Approach | Trade-off | Verdict |
|---|---|---|
| Through the agent's own sendable mailbox, as a new guard action modelled on the preflight test | No new secret and no second path to the outside (invariant 1). An agent whose mailboxes are all paused cannot email, so that alert shows only on the screens. | **Chosen** |
| A separate alerts mailbox for the whole install | Works when every mailbox is paused. Needs an install-wide secret and a sender outside the guard. | Rejected for now |

## 5. The sending setup

### 5.1 What runs where

| | Company mail | Outreach mail |
|---|---|---|
| Domain | The owner's company domain | A separate outreach domain, bought for this |
| Mailboxes | info@, support@, employees | 3 named mailboxes to start, used only by one agent |
| Server and address | The one Stalwart server on the owner's VPS | The same server and the same address |
| Who sends | People, from a mail program | Outreach, through `safety.Guard` |
| Volume | Person-to-person business mail | 20 a day at most, every message to a lead counted |

The server keeps one name and one reverse name. Each domain publishes its own MX, SPF, DKIM and DMARC records, as [mail-server.md](./runbooks/mail-server.md) §5 describes. The outreach domain's mailboxes are added to the agent as "Your own mail server" and pass the existing preflight. The company domain's mailboxes are never added to Outreach.

No part of Outreach, and no agent that builds or runs it, logs in to the mail server. That rule is unchanged.

### 5.2 The accepted risk, and what to watch

Receivers judge mail partly by the address it comes from. If the outreach mail is reported as spam or the address is listed, the company's mail is delivered worse too, and the VPS provider could act against the server that hosts Outreach. The owner accepted that for a start at low volume. What keeps it small:

- **The ceiling of 20 a day** (§8.2), and the pool's per-mailbox ramp, which starts at 5 new contacts a day. The lower always wins.
- **A person reviews every email** unless the owner turned that off (§8.4), and only verified leads are drafted (§6.4).
- **The pool's automatic pause** on bounces, stop requests and refusals, with lower thresholds (§8.3). A pause needs the owner to resume it.
- **The daily blocklist check.** A listing pauses every own-server mailbox. On a shared address it also means company mail is affected, so the alert says so.
- **Google Postmaster Tools** for the outreach domain, and **Microsoft SNDS** for the address. Both are free. At 20 a day they may show little or nothing; the runbook says what an empty chart means.
- **A manual blocklist lookup** each week in the first month, by the go-live runbook.

### 5.3 When outreach moves to its own server

Any one of these:

- before the ceiling of 20 is ever raised: more than 20 a day needs its own server first;
- any blocklist listing of the address;
- a pause for `refused`, `server_refused` or `blocklisted`;
- a low or bad reputation in Postmaster Tools, or company mail starting to land in spam;
- any warning from the VPS provider.

Moving is the existing runbook on a second rented machine: repoint the outreach domain's MX, SPF and reverse name, and change the agent's mail server. The ceiling stays 20 at the new address.

### 5.4 The pace check

Outreach's pacing today, read from the code: each mailbox sends at most one message per `sequence.tick` (every 5 minutes), and never within 90 seconds of its last. So 3 mailboxes average under one message a minute. But every mailbox with a message due is dispatched at the same tick, up to four at once. With 5 mailboxes that is 5 messages inside a few seconds, which is the provider's whole limit, with any company mail in that minute on top.

So the limit is held twice:

- **In Stalwart:** one outbound rate limit with no key, 3 messages a minute, which counts every delivery from the server together. Stalwart postpones a delivery over the limit and tries again; it does not refuse it (Stalwart's "Outbound rate limits" page, read 2026-12-11). The owner sets it by the runbook. It covers company mail, delivery reports and every agent.
- **In Outreach:** the send jobs one tick creates for own-server mailboxes run 30 seconds apart (CO-190). One agent therefore hands the server at most 2 messages a minute, whatever Stalwart is set to.

## 6. Who gets a first email

### 6.1 Unattended addresses

Today only the domain of a found address is checked. `noreply@`, `abuse@`, `postmaster@`, `privacy@`, `jobs@` and placeholders such as `yourname@gmail.com` get through, from the site check, from the map source and from a CSV file.

`leads.IsUnattended(address)` reports an address no buyer reads. It compares the whole local part, in lower case and without a `+tag`, with a fixed list in code:

- **Machines:** `noreply` and its spellings, `mailer-daemon`, `postmaster`, `hostmaster`, `abuse`, `bounce`, `unsubscribe`, `root`.
- **Wrong desks:** `privacy`, `dpo`, `gdpr`, `legal`, `compliance`, `security`, `jobs`, `careers`, `recruiting`, `hr`, `press`, `billing`, `invoices`, `accounting`, `webmaster`.
- **Placeholders nobody could mistake for a person:** `yourname`, `youremail`, `your.email`, `username`, `firstname.lastname`, `john.doe`, `jane.doe`. The placeholder domains the site check already drops stay a site-check rule, because this repo's own fixtures use `example.com`.

`info@`, `contact@`, `hello@`, `office@`, `sales@`, `admin@` and `support@` are **not** on it. They are how a small business publishes its address, and they are the addresses `companies_only` countries require (`safety.roleAddress`, which is a different list and is not changed).

Where it applies:

- `leads.Upsert` never stores an unattended address as an email identity. The lead is kept, so the site check can still find a better address.
- The site check drops them before it counts its limit of addresses, and it compares addresses with the domain the site redirected to, not only the one first asked for.
- The map source keeps a tagged address only when it is at the site's own domain or a free-mail provider, which is the site check's rule.
- A hand-added lead with such an address answers 422 with a sentence. A CSV row is imported without the address and says so.
- `leads.NormalizeEmail` also refuses what a mail server would refuse: a local part over 64 characters, two dots in a row, or characters outside the usual set.

### 6.2 Domains that receive no mail

Nothing checks that a recipient's domain can receive mail. A lead whose domain has lapsed is a certain bounce.

- `mailcheck.Checker.Receives(ctx, domain)` answers from DNS alone. A domain receives mail when it has a usable MX record, or, with no MX record at all, an address record (the fallback SMTP itself uses). A null MX (a single record naming "."), or a domain that does not exist, is a no. A timeout or a server failure is an error, which means "not known yet".
- A new table, `recipient_domains` (`domain` PK, `receives_mail`, `checked_at`), keeps definite answers: a yes for 30 days, a no for 7. Free-mail domains are not looked up.
- `campaign.Service.Contactable(ctx, leadID)` returns the lead's addresses a first email may go to, and when there are none, why: `do_not_contact`, `no_address`, `unattended_address`, `no_mail_server` or `not_checked`. It reads the database and never the network. It is wired with `campaign.WithRecipientCheck`.
- The hourly `campaign.enroll` job looks up the domains it has no fresh answer for, at most 50 a run, then enrols only leads that are contactable. A lookup that timed out leaves the lead for the next run.
- Drafting writes only to a contactable address.

Both checks happen before a draft is written, so the owner never approves an email to a dead address. Follow-ups and replies are not checked again: a domain that dies mid-sequence bounces, and the bounce path handles it. The guard does no DNS.

### 6.3 Imported and hand-added leads

Today a CSV or hand-added lead is never site-checked or scored. It reaches a campaign only if the owner moves it to Qualified by hand.

- After an import or a hand-added lead, the API queues `sitecheck.run` for each new lead with a website, as the map source does. Scoring follows the site check as it does today.
- The lead's JSON carries `Contactable`'s answer. The Leads list shows a short label and the lead page a sentence, for example "Its domain has no mail server".
- The import answer says, per row, when an address was dropped and why.

### 6.4 Verifying a lead

Today a lead that scores well is enrolled and drafted. Nothing asks whether the business is real and still operating. R9 adds one step between scoring and drafting, in a new package, `internal/verify`.

**When.** Today `lead.score` moves a lead that fits to `qualified`, and only qualified leads are enrolled. From R9 scoring queues `lead.verify` instead, and only verification, or the owner, moves a lead to `qualified`. Campaigns and drafting need no new gate: they already take qualified leads only. A verdict is kept for 90 days.

**What it reads.** Only public pages, through the site check's safe client: public addresses only, `robots.txt` honoured, a size limit, one request a second per host, no login and no form.

| Signal | Source | How |
|---|---|---|
| The site is reachable and current | The lead's own site: its home page and up to two of its contact, about or imprint pages | The site check's result and its `outdated_year` finding |
| It is operating | The same pages | Code looks for closed, for-sale and parked-domain wording, and keeps the sentence it found |
| It is who the source said | The same pages, against the lead's record | The name and the city the source gave. Street and phone are not kept on a lead today, so comparing them is deferred (§17) |
| Its mail works | DNS | Already required: only a contactable lead (§6.2) is verified |
| The domain's age | The registry's public RDAP record, where the registry has one | A domain registered in the last 90 days is a caution |
| Its social profiles | The links its own site publishes | Recorded by network. A profile is fetched only where that host's `robots.txt` allows it, and never on LinkedIn |

**The verdict.** Code turns the signals into the highest verdict the lead may get. A lead can be `verified` only when its site is reachable, the name matches and nothing says it has closed. The model (the `review` task, which the fact check already uses) then reads the signals and page excerpts and answers `verified`, `unsure` or `reject`, with a reason and the pages it relied on. The model can lower the verdict and never raise it, so wording on a page cannot talk a lead in. An answer that does not parse, or that cites a page the step did not fetch, is `unsure`.

**What follows.**
- `verified`: the lead moves to `qualified`, so it may be enrolled and drafted.
- `unsure`: the lead stays where it is and nothing is drafted. It is listed for the owner in Needs you. The owner presses "It's real" or "Skip it", and that decision is stored as a verdict of its own. Moving a lead to Qualified by hand counts as "It's real".
- `reject`: the lead moves to `disqualified`, with the reason shown on its page.

Each verdict is one row of a new append-only table, `verifications`, with its signals and its sources. The lead page shows the verdict, the reason and the sources as links. A hand-added or imported lead passes through the same step, so a lead with no website is `unsure` until the owner says it is real.

### 6.5 Web search

The owner's decision 9. Search adds what the rest of the web says about a business. It is one signal among the others, and it is optional.

**In verification** (CO-197). When the agent has a Searcher, `lead.verify` makes at most 3 queries a lead; the first is the business name with its city. A query holds the name, the city and the domain, never an email address. Results are cached per query for 30 days in a new table, `web_searches`. Two signals come from them: whether the lead's own domain appears among the results, and whether a result says the business has closed. The results are stored with the verdict as sources. A result can lower a verdict and never raise it. When search errors, times out or returns nothing, verification records that and carries on with the site, the record and DNS; it never waits or retries for search.

**The service** (CO-199). SearXNG runs as a service in `docker-compose.yml`: the official image pinned by tag, on the internal network with `outreach` only, never published, with `mem_limit: 512m`. Its settings live in `deploy/searxng/settings.yml` so they can be reviewed: JSON output on, its own rate limiter off (only `outreach` calls it), and a small fixed list of engines with every other engine off. The task chooses the engines, with a reason for each; candidates are `duckduckgo`, `bing`, `brave`, `mojeek` and `wikipedia`.

**The client** (CO-199). `internal/searxng` implements `verify.Searcher`. One client serves the whole install, so the pace holds across agents: one search at a time, at least 2 seconds between searches, no retry. `OUTREACH_SEARXNG_URL` names the service (Compose sets `http://searxng:8080`); unset, search is off. `install.sh` and the Dokploy deploy need no extra step.

**The limits of the accepted risk.** No captcha solving, no proxies, no rotating addresses, and no change to the user agent to look like a person. If an engine blocks or errors, SearXNG suspends it by its own rules and we change nothing to get around that. With every engine suspended, search simply returns nothing and verification carries on.

**Memory.** SearXNG's documentation gives no figure (read 2026-12-11), so the task measures it. The cap of 512 MB is a real cost on the owner's 2-vCPU VPS: the stack's limits already add up to about 1.3 GB for the service and its proxies, 3.2 GB more with publishing on, and 1 GB for each browser.

**Not wired.** Search as a source of leads (`source.web.search`) and `strategy.WithWebSearch` stay off. Neither is trivial: both would add volume that the limits above do not cover.

## 7. Reading mail

### 7.1 Every stop is a stop

Every email carries `List-Unsubscribe: <mailto:…?subject=unsubscribe>`. A mail program that uses it sends a new message with that subject and an empty body. Today stop detection reads only the body, and the auto-reply branch runs first. So a header unsubscribe goes to the model, and one marked as automatic only delays the sequence a week.

- A message is a stop when its subject, trimmed and in lower case, is exactly `unsubscribe`, or when its own text holds a stop phrase. This is checked in code, before the auto-reply branch and before the model.
- An auto-reply with a stop phrase is a stop. An ordinary out-of-office is treated as today.
- A header unsubscribe quotes no message, so it is matched by its sender's address and then its domain, which `inbox.match` already does. One that matches no lead still puts its sender's address on the do-not-contact list, and raises one alert.
- The junk folder is read as well as the inbox (the folder the server marks as junk), under the same rule: only messages addressed to that mailbox. A stop request filed as spam is still a stop.

### 7.2 Reports and bad messages

- **A delayed-delivery report is not a bounce.** Only a report whose action is `failed` suppresses the address and counts against the mailbox. Today a "delayed" notice does both.
- **A report that matches no message** raises one alert instead of being dropped.
- **One unreadable message** no longer fails the whole fetch. It is skipped, the channel reports it through `email.Config.OnUnreadable`, one alert names the mailbox, and the cursor moves on. Today it stops reading, and sending too, because every send re-reads the mailbox first.

## 8. Sending

### 8.1 The company domain

- `OUTREACH_COMPANY_DOMAIN` is read once at start into `config.Config.CompanyDomain` and handed to each agent through `app.Options.CompanyDomain` and on to its guard (`safety.WithCompanyDomain`). `install.sh --company-domain <name>` writes it; on Dokploy it is set in the app's environment. Unset, nothing changes.
- `Guard.Authorize` refuses, with the new reason `company_domain`, any send whose mailbox is at that domain or a subdomain of it. It is checked right after `mailbox_not_ready`, for every action: first contacts, follow-ups, replies, preflight tests and owner alerts.
- Adding such a mailbox on Connections (the handler asks `Guard.IsCompanyDomain`) answers 422: "This is your company's domain. Outreach never sends from it." The Connections screen shows the company domain, read-only.
- The server's own name may be under the company domain. Only a mailbox's address is checked.
- **Mailboxes on a custom domain that are not own-server** (a Gmail-style mailbox at the owner's own domain) get no DNS check today. `mailcheck.Checker.Sender(ctx, domain)` reads whether SPF and DMARC records exist, and Connections shows a warning when one is missing. It is a warning: it does not block the mailbox.

### 8.2 The ceiling of 20

Today the server-wide ramp counts first contacts only, so follow-ups and replies go out on top of it, and it climbs from 20 to 300 a day by itself.

- **One constant replaces the ramp:** 20 messages a day for each mail server, in `safety` and in the registry. It does not climb, and nothing on a screen changes it.
- **Every message to a lead counts and is held when the day is full:** first contacts, follow-ups and replies the owner approved. A held message waits for the next local day (`server_cap`, `fleet_server_cap`) and shows its new time as any rescheduled message does. The mail-server panel on Connections shows how many of today's 20 are used.
- **Within a day, replies go first,** then follow-ups, then first contacts, so a short day serves the people already in a conversation.
- **Never 21.** The per-mailbox caps and ramp still apply, and the lower limit wins, so no mix of mailboxes passes the ceiling. Inside one agent, `Begin` already re-counts in the transaction that records the intent. Across agents, the registry takes the place when `Begin` asks (`CheckRequest.MessageID` and `Reserve`), not when the send is confirmed, so two agents can never both take the twentieth. A send that then fails keeps its place, so a day may end below 20 and never above.
- **Enrolment follows it.** `EffectiveCap` already takes the lower of the mailboxes' sum and the server's limit for first contacts, so drafts are not written far ahead of what can be sent.
- **Spacing:** the send jobs of one tick for own-server mailboxes run 30 seconds apart (§5.4).
- **Outside the count:** the preflight test and the owner alert, which go only to the owner's own addresses, at most one an hour each.

In plain numbers: with a three-step sequence, 20 a day is about 6 new businesses a day once follow-ups and replies are flowing.

### 8.3 Telling failures apart

Today every failure before the message data counts against the message, and three end the enrolment as `send_failed` with no alert. A DNS fault or Gmail's daily limit therefore ends good enrolments.

| What happened | Today | R9 |
|---|---|---|
| The server refuses the recipient for good (a 5xx answer to RCPT) | Counts against the message | A bounce: the address is suppressed, the enrolment stops as `bounced`, and the mailbox's health counts it. Wrapped as `channel.ErrRecipientRefused`. |
| The server refuses the recipient for now (4xx) | Counts against the message | Unchanged: retried hourly, and the third ends the enrolment as `send_failed`, now with an alert |
| The login is rejected | The mailbox pauses (`login_rejected`) | Unchanged, and the message is not counted |
| The server refuses the sender (for example a daily limit) | Counts against the message | The mailbox pauses (`sender_refused`) with an alert; the message waits, uncounted |
| DNS, connection or TLS fails | Counts against the message | The message waits an hour, uncounted. Three in a row with no send between pause the mailbox (`server_unreachable`) with an alert |

Also in this area:

- **Pause thresholds** take effect at low volume: at least **3** bounces over 5% of confirmed sends, or at least **3** stop requests over 3% of people contacted. They were 5 and 5. They stay constants.
- A send held by a paused mailbox writes one `send.blocked`, not one on every tick.
- A message left `sending` after its ledger row was confirmed is marked sent by the next tick.
- The SMTP greeting names the mailbox's domain, not `localhost`.

### 8.4 Who presses send

Today sending begins by itself. After 20 sequences in a row approved without an edit, `approval.promote` makes a campaign trusted, and from then on `drafting.checkFacts` and `approval.approveTrusted` let its sequences go out with no review. The `auto_mode` setting, which looks like the switch for this, is read by nothing.

- **A new setting, `send_without_review`,** per agent, false by default. `auto_mode` and `settings.AutoMode` are removed.
- **Off:** every sequence and every reply waits in Approvals, whatever the campaign's trust. `approveTrusted` returns at once, and the fact check's model call is skipped. A campaign can still earn trust, but trust alone sends nothing.
- **On:** a campaign's sequences go out without review only once that campaign has earned trust (the streak of 20) and the draft passes the fact check. One in ten is still shown to the owner afterwards (invariant 18).
- **Always:** replies to people who wrote in wait for the owner (invariant 17). Every send goes through `safety.Guard`, every cap and the ceiling of 20.
- **Turning it on** is the owner's act on the agent's Settings screen. The screen lists the campaigns that have already earned trust and will start at once, and the change is recorded (`settings.changed`).
- **Turning it off** returns every campaign to review all, and any step not yet sent that no person reviewed goes back to Approvals.
- **The words on the Settings screen:** "Send without my review. Off: every email waits for you in Approvals. On: once a campaign has had 20 sequences in a row approved without an edit, its emails go out without waiting for you. Replies always wait for you."
- **What approving covers,** said on the Approvals button: "Approve all 3 emails. Email 1 goes at the next free time, email 2 on day 4 and email 3 on day 10, unless they reply or ask to stop." This is today's behaviour; only the words are new.

## 9. Running

### 9.1 Restarts

At start the queue requeues only `running` jobs older than 15 minutes. A job orphaned by a kill keeps its dedupe key, so its schedule cannot enqueue again until then, and Docker kills after 10 seconds while handlers are given 30.

- At start, **every** `running` job is requeued, without counting an attempt. One process holds a data directory (`cmd/outreach/lock.go`), so nothing else can be running them. Handlers are already written to run more than once, and a re-run send finds its open ledger row and is shown to the owner, never sent again (invariant 2).
- `stop_grace_period: 45s` on the `outreach` service (CO-193).
- `TestStaleRunningJobIsRequeuedOnStart` asserts the old rule and is rewritten.

### 9.2 The budget, dead jobs and old rows

- **The budget.** Today a job that meets `llm.ErrBudgetExceeded` uses its five attempts in about 2.6 hours and dies. The budget error will say when the budget's next day starts, and the queue requeues the job for then without counting an attempt. The queue learns this from a method on the error (`RetryAt() time.Time`), so `jobs` still imports nothing below it.
- **Cost unknown.** A model reply without a cost is stored as zero, so the budget cannot see it. The Costs screen shows "cost unknown" for such calls and says the budget cannot count them.
- **Dead jobs.** `(*jobs.Queue).OnDead(fn)` is called when a job dies. `wire.go` uses it to raise an alert.
- **Old rows.** A daily `jobs.prune` deletes `done` and `dead` jobs older than 30 days. The action log keeps the history.

### 9.3 Backups

There are none today.

- `store.Backup(ctx, db, dir, keep)` writes a copy with `VACUUM INTO` and keeps the newest `keep`.
- **Nightly, keeping 7:** each agent's database by a daily `system.backup` job, into `/data/agents/<id>/backups/`. The registry and the sign-in database by the host's daily pass, into `/data/backups/`.
- **Before a migration:** when a database that already holds data has a migration waiting, a copy is written beside it first. Migrations are forward-only, so this copy is the way back. CO-187 lands a wave before R9's first migration (CO-183).
- **The do-not-contact list** is written nightly as `do-not-contact.csv` in `/data/backups/`, and the account screen has a download for it (`GET /api/suppressions.csv`, behind the gate).
- Backups stay in the data volume. They protect against a bad migration or a damaged file, not against losing the server. A copy off the server, and restoring, are runbook steps. Secrets are not copied.

### 9.4 Alerts that leave the app

On a server the desktop notification does nothing, so an alert waits until the owner opens the app.

- **New alerts:** a dead job (§9.2), an enrolment ended as `send_failed` (§8.3), a report or unsubscribe that matched nothing, and a skipped message (§7). All use the kind `needs_review`.
- **By email.** The agent's setting `alert_email`, empty by default, is the owner's own address. It is set on the agent's System screen. A job, `alerts.email`, every 15 minutes, sends one message listing the titles of unread alerts not yet emailed, at most once an hour. It holds no lead's address and no message text, and it links to Needs you.
- **Through the guard.** The guard learns the action in CO-188, with the company-domain rule. `sequence.Runner.SendOwnerAlert` runs `Authorize` → `Begin` → `Send` → `Confirm` with the new action `owner_alert`, built like `preflight_test`: only to an address that belongs to no lead and is not suppressed; outside the caps, ramps, hours and country rule; no `send_ledger` row. It leaves from the agent's first sendable mailbox.
- **The gap:** a paused mailbox sends nothing (invariant 16), so an agent whose mailboxes are all paused cannot email. That alert shows on the screens only.

### 9.5 The service itself

- `Strict-Transport-Security` when the public address is HTTPS, and `X-Content-Type-Options: nosniff`, on every answer.
- In Compose: `stop_grace_period: 45s` on `outreach` (§9.1), `OUTREACH_COMPANY_DOMAIN` passed through (§8.1), and `cpus` limits on the browser and Postiz containers, which have memory limits only.

## 10. Names added

This section is the authority for R9's names.

| Kind | Names |
|---|---|
| Packages | `internal/verify`, after `scoring` and before `campaign` in architecture §3; `internal/searxng`, after `verify` |
| Tables | Migration `0008`: `recipient_domains` (`domain` PK TEXT, `receives_mail`, `checked_at`). Migration `0009`: `verifications` (`id`, `lead_id` FK, `verdict` (`verified`, `unsure`, `reject`), `decided_by` (`agent`, `owner`), `reason`, `signals_json`, `sources_json`, `model`, `checked_at`; append-only), and `web_searches` (`query` PK TEXT, `results_json`, `searched_at`) |
| Exported | `leads.IsUnattended`; `mailcheck.Checker.Receives`, `.Sender`; `campaign.Service.Contactable`, `campaign.WithRecipientCheck`; `verify.New`, `(*verify.Service).HandleVerify`, `.Latest`, `.Decide`, `verify.Searcher`, `verify.Result`, `verify.WithSearcher`; `searxng.New`, `(*searxng.Client).Search`; `app.Options.Searcher`; `safety.WithCompanyDomain`, `(*safety.Guard).IsCompanyDomain`; `app.Options.CompanyDomain`; `safety.ServerCeiling`; `channel.ErrRecipientRefused`, `channel.ErrSenderRefused`, `channel.ErrUnreachable`; `email.Config.OnUnreadable`; `(*jobs.Queue).OnDead`; `store.Backup`, `store.BackupBeforeMigration`; `(*fleet.Store).WriteSuppressionsCSV`; `(*approval.Service).ReturnUnreviewed`; `(*pool.Service).CheckSender`; `sequence.Runner.SendOwnerAlert` (returns sent, err), `(*sequence.Runner).EmailAlerts`; `app.Options.PublicURL`; `config.Config.CompanyDomain`; `fleetclient.CheckRequest.MessageID`, `.Reserve` |
| Job kinds | `lead.verify {lead_id}`, `system.backup` (daily), `jobs.prune` (daily), `alerts.email` (every 15 min) |
| Action types | `lead.verified`, `alert.emailed` |
| Email action | `owner_alert` |
| Guard reason | `company_domain`, after `mailbox_not_ready` |
| Pause reasons | `sender_refused`, `server_unreachable` |
| Contact reasons | `do_not_contact`, `no_address`, `unattended_address`, `no_mail_server`, `not_checked` |
| Settings keys | `send_without_review` (bool, false), `alert_email` (string, empty), `alerts_emailed_through` (alert id) |
| Environment | `OUTREACH_COMPANY_DOMAIN`, `OUTREACH_SEARXNG_URL` |
| Compose service | `searxng` |
| Routes | `GET /api/suppressions.csv`, `POST /api/agents/{id}/leads/{lid}/verdict`, `GET` and `PUT /api/agents/{id}/system/alerts` |

Removed: the `auto_mode` key and `settings.AutoMode`; the server-wide ramp from 20 to 300, which one constant of 20 replaces; `staleLock`. Changed: the pool's minimum counts, from 5 to 3.

## 11. The runbooks

`docs/runbooks/go-live-email.md` still describes version 1: `secrets.env`, launchd and `127.0.0.1`. CO-194 rewrites it for R8 and extends `mail-server.md`.

**Go live,** in order:
1. The time zone. Working hours default to "Local", which on a server is the container's zone. Set the zone by name on the Sending screen and check the hours.
2. The company domain is set on the install, and the Connections screen shows it.
3. DNS for each sending domain: the five preflight records, checked by the preflight.
4. The Stalwart limit of 3 a minute (§5.4).
5. Sign-ups, all free: Google Postmaster Tools, Microsoft SNDS, and Yahoo's complaint feedback loop.
6. A manual lookup of the server's address at Spamhaus.
7. A backup exists, and the owner has copied one off the server.
8. The cost field: after the first model call, Costs shows a cost, not "cost unknown".
9. The alert address is set, and a test alert arrives.
10. "Send without my review" is off. The runbook says what it does and advises leaving it off for the first weeks.
11. The dry run to the owner's own addresses, then the first real campaign: one city, one category, US only, daily cap 5.

**Mail server:** a new section, "Company mail and outreach mail on one server": the table in §5.1, why the domains are separate, the accepted risk, what to watch, and when and how to move (§5.3). The section "The first six weeks", which describes the ramp to 300, is rewritten for the ceiling of 20.

**Install guide:** the company domain, and that the search service needs no step and up to 512 MB of memory.

Every outside fact is checked against its current official page and cited, as `mail-server.md` does today.

## 12. Invariants

None is weakened. Touched:

- **1, one path to the outside.** The owner alert is a new action through the same guard path.
- **2, never twice.** Requeueing at start relies on it and does not change it.
- **3, do-not-contact is permanent.** More kinds of stop reach it.
- **8, the agent reads only its own mail.** The junk folder is read under the same rule.
- **15, guardrails are not settings.** The thresholds, the ceiling of 20 and the unattended list are constants. The company domain is fixed at install. `send_without_review` turns no guardrail off: it is the owner's choice of who approves, and off is the default.
- **16, a paused mailbox sends nothing.** Not even an alert.
- **17, replies wait for the owner.** Unchanged. The ceiling can delay an approved reply to the next day; it never sends one unapproved.
- **18, a trusted draft goes out only after its checks pass.** It now also needs the setting on.

Added:

- **R9-1. A first email goes only to an attended address at a domain that receives mail,** checked before the draft reaches the owner.
- **R9-2. A stop never depends on the model or on a folder.** The subject of a header unsubscribe, a stop phrase in any message and a message in the junk folder all count.
- **R9-3. The company domain never sends outreach.** With a company domain set, the guard refuses every send from it.
- **R9-4. Never more than 20 messages to leads in a day from one mail server,** replies included, whoever approved them. Nothing on a screen changes that.
- **R9-5. No migration runs on a database that holds data without a copy made first.**
- **R9-6. Nothing sends without a person unless the owner turned that on for the agent.** Trust alone sends nothing, and nothing turns the setting on but the owner.
- **R9-7. Only a verified lead is drafted.** The model can lower a verdict and never raise it. Verification logs in to nothing and never fetches a LinkedIn page.
- **R9-8 (replaces 21). One searcher for the install.** Every search goes through one client, one at a time and at least 2 seconds apart, at most 3 a lead. SearXNG is never published, asks only the engines in its settings file, and nothing is built to get around a block. Search failing never stops verification.

## 13. Tests and CI

- Each rule is written test-first in its own package, with `clock.Fake`, the fake resolver in `mailcheck`, the fake model, and the in-process SMTP, IMAP and site servers. No test reads real DNS or a real site.
- Untested branches in `safety`, `sequence`, `approval` and `channel/email` are blockers. Each row of the table in §8.3 is a named test.
- The edges are tested: 2 bounces never pause and 3 of 59 do; the 20th message goes and the 21st waits, for each action and with two agents racing.
- Verification is tested with pages and search results that try to instruct the model: the verdict never rises above what the signals allow. Search is tested with a fake Searcher, and with one that fails. No test starts SearXNG or reaches a search engine.
- `deploy/compose_test.go` pins `stop_grace_period` and the `cpus` limits. The e2e harness gains a company domain and a fake resolver for recipient domains.

## 14. Tasks, waves and routing

Eighteen tasks. Each has a task file in `docs/tasks/`, which holds its exact `owns` and its named acceptance tests. Every D4 task runs on `claude-xhigh` and every other task on `claude-high`; Copilot's quota is used up, so `copilot-auto` is not used.

- **Migrations:** `0008` belongs to CO-183 and `0009` to CO-197, which depends on it, so only one is ever in flight.
- **Ownership:** tasks in one wave share no file. A few files have to pass from one task to a later one that depends on it: `internal/store/schema_test.go`, which pins every table (CO-183, then CO-197); the end-to-end harness files, which every change to the pipeline must keep green (CO-196, then CO-183, then CO-197); and, for the search service, `docker-compose.yml` with its test (CO-193, then CO-199) and `serve.go` with `build.go` (CO-188, then CO-199).
- **Wave 55 is wide.** Its seven tasks share no file; the cap of 5 Claude workers paces it, and CO-196 goes first.

| ID | Title | Wave | Difficulty | Profile | Depends on |
|---|---|---|---|---|---|
| CO-196 | Nothing sends without a person unless the owner says so | 55 | D4 | claude-xhigh | 181 |
| CO-182 | Unattended addresses never become a contact | 55 | D3 | claude-high | 181 |
| CO-184 | A header unsubscribe, or a stop in an auto-reply, is a stop | 55 | D4 | claude-xhigh | 181 |
| CO-185 | Jobs survive a restart, wait out the budget and say when they die | 55 | D4 | claude-xhigh | 181 |
| CO-186 | Sending failures are told apart, and a mailbox pauses sooner | 55 | D4 | claude-xhigh | 181 |
| CO-187 | Backups: nightly, before a migration, and the do-not-contact list | 55 | D3 | claude-high | 181 |
| CO-188 | The guard: the company domain never sends, and the owner alert is its own action | 55 | D4 | claude-xhigh | 181 |
| CO-183 | A first email goes only to a domain that receives mail | 56 | D4 | claude-xhigh | 182, 187 |
| CO-189 | Reading survives a bad message, reads the junk folder and tells a delay from a bounce | 56 | D3 | claude-high | 184 |
| CO-190 | The ceiling of 20: every message counts and is held, replies included | 56 | D4 | claude-xhigh | 186, 188 |
| CO-193 | Safe headers, a clean stop and bounded containers | 56 | D2 | claude-high | 185, 188 |
| CO-192 | Alerts reach the owner by email | 57 | D4 | claude-xhigh | 185, 186, 188, 189 |
| CO-197 | Every lead is verified before it is drafted | 57 | D4 | claude-xhigh | 183, 196 |
| CO-191 | Imported and hand-added leads are checked, scored and explained | 58 | D3 | claude-high | 183, 197 |
| CO-198 | Verdicts on screen, and the owner decides the unsure ones | 58 | D4 | claude-xhigh | 183, 197 |
| CO-199 | Web search for verification: the SearXNG service and the Searcher | 58 | D4 | claude-xhigh | 188, 193, 197 |
| CO-194 | The go-live runbook for R8, and company mail beside outreach mail | 59 | D2 | claude-high | 187, 188, 190, 192, 193, 196, 198, 199 |
| CO-195 | R9 end to end | 59 | D3 | claude-high | 182–193, 196–199 |

What each builds: CO-182 §6.1 · CO-183 §6.2 · CO-184 §7.1 and the unmatched report of §7.2 · CO-185 §9.1 and §9.2 · CO-186 §8.3 · CO-187 §9.3 · CO-188 §8.1 and the guard's side of §9.4 · CO-189 the rest of §7.2 and the junk folder · CO-190 §8.2 and the spacing of §5.4 · CO-191 §6.3 · CO-192 §9.4 · CO-193 §9.5 · CO-194 §11 · CO-195 §15 · CO-196 §8.4 · CO-197 §6.4 up to the verdict, and the search signal of §6.5 · CO-198 the rest of §6.4 · CO-199 the service and the client of §6.5.

## 15. Exit check

`TestFirstSendIsSolid` in `internal/e2e`, through the JSON API only, with fake DNS, SMTP, IMAP, sites, model and Searcher:

1. A fresh install with a company domain. The owner signs in and creates an agent. Adding a mailbox at the company domain answers 422. A mailbox on the outreach domain is added and passes its preflight.
2. A CSV import of five leads: a good address, `noreply@`, a placeholder, a domain with a null MX, and a domain whose lookup times out. Only the first becomes contactable, and each of the others carries its reason in the leads API. When the slow lookup answers, a later run takes that lead on.
3. **Only verified leads are drafted.** Three contactable leads: one whose site matches, one whose site says it has closed, and one with no site. Only the first gets a draft. The second is disqualified with its reason. The third is listed as unsure, and gets a draft only after the owner's "It's real".
4. **Search is evidence, and optional.** The fake Searcher's results for the first lead appear among its verdict's sources. With the Searcher failing, a fourth lead is still verified from its site.
5. **Nothing sends without approval.** With `send_without_review` off, a campaign that has earned trust gets a new sequence: it waits in Approvals, and the fake mail server receives nothing until the owner approves it. Then the setting is turned on: the next fact-checked sequence of that campaign goes out, and a reply still waits. Turned off again, the next one waits.
6. **The ceiling holds with replies.** Nineteen messages have gone today. An approved follow-up goes as the twentieth. An approved reply and an approved first contact then both wait, and both go the next day, the reply first. A second agent on the same server cannot send a 21st either.
7. A job is left `running` and the agent is stopped and started. The job runs again, its schedule enqueues again, and no email is sent twice.
8. A message with the subject `unsubscribe`, an empty body and no reference arrives from a lead. The lead is on the do-not-contact list with no model call, and its planned steps are cancelled. An auto-reply holding "please remove me" does the same for a second lead.

A second check, by hand and with screenshots, on the owner's VPS. It sends nothing to a real person: every recipient is an address the owner controls.

1. The PM deploys R9 with the owner's go-ahead and sets the company domain. The owner sets up the outreach domain and the Stalwart limit by the runbook; nobody else logs in to the mail server.
2. The owner adds the outreach mailboxes, passes the preflight, and confirms the preflight test arrived. A company mailbox is refused on screen.
3. The runbook's dry run, with "Send without my review" off: a hand-added lead that is the owner's second address shows as unsure, the owner presses "It's real", approves the draft and receives it. Then a "stop" reply, and an unsubscribe sent with the mail program's own button. Free-mail addresses are used, because a stop is permanent.
4. The container is restarted mid-run and carries on. The next morning a backup exists and the do-not-contact file downloads.
5. A test alert arrives at the owner's address.

## 16. Calls made while writing this, for the owner to check

Any can be changed. The first three matter most.

- **Web search runs through SearXNG, as the owner decided, as an accepted risk** (§6.5). Three things for the owner to know. First, the engines it queries do not allow automated queries, so any of them may block the server's address for search; that does not touch mail, and verification carries on without search. Second, as far as we know SearXNG's stock behaviour is to send engines a browser-style user agent. We change nothing about it, but it is the tool's own default, not a neutral one; CO-199 confirms it and reports it. Third, the limits in §6.5 are fixed in code and in the settings file, not on a screen.
- **"Send without my review"** (§8.4), as proposed: off by default for every agent. Off, every sequence and reply waits, whatever a campaign's trust. On, a campaign sends without review only after its streak of 20 and a passed fact check. Replies always wait. Every send still passes the guard and every cap. Two details are ours: turning it on starts at once for campaigns that already earned trust (the screen lists them), and turning it off sends every campaign back to review all and returns unreviewed steps to Approvals.
- **The ceiling of 20 is per mail server** (§8.2), which covers every own-server mailbox of every agent. A Gmail-style mailbox is not on that server and keeps only its own caps; the owner has none. The preflight test and the owner alert go only to the owner and are not counted. A failed send keeps its place, so a day can end under 20. In practice 20 is about 6 new businesses a day.
- **Verification runs on every lead that scores well,** as its own job after scoring, and reuses the `review` model (§6.4). A lead with no website is always unsure, and moving a lead to Qualified by hand counts as the owner's "It's real". A domain's registration date is read from RDAP. Name and city are compared; street and phone are not kept on a lead today, so they wait.
- **The company domain is set at install, not on a screen** (§8.1). The PM sets it on the VPS.
- **Outreach's own spacing is per agent.** Across agents and company mail, Stalwart's limit is what holds (§5.4).
- **Alert emails use the agent's own mailbox,** so an agent with every mailbox paused cannot email (§9.4). A separate alerts mailbox would close that gap at the cost of a new install-wide secret.
- **The unattended list** (§6.1). `info@`, `sales@`, `admin@` and `support@` stay allowed.
- **A domain's answer is kept 30 days for a yes and 7 for a no,** with at most 50 lookups an hour (§6.2).
- **An unsubscribe that matches no lead still suppresses its sender,** and the junk folder is read (§7.1).
- **A mailbox pauses at 3 bounces or 3 stop requests,** after one sender refusal, or after three connection failures in a row (§8.3). Each pause needs the owner to resume it.
- **Backups stay on the server's volume,** and secrets are not copied (§9.3). An off-server copy is by hand.
- **The time zone is a runbook step,** not a new block on sending (§11). **A write timeout on the server is deferred:** it risks the remote view and long downloads for little gain.
- **The server's name.** One address has one reverse name. The runbook will name the server under the company domain, since that name serves company mail first.
- **One release.** The first real send waits for all of R9, not only the P0 tasks.

## 17. Deferred, and left to the builder

**Deferred:**
- Raising the ceiling of 20, which needs outreach on its own server first.
- Search as a source of leads, comparing street and phone, a write timeout on the server, and Overpass's `remark` field, which is read as an empty result.
- A public one-click unsubscribe endpoint, recipient time zones, send slots across agents, a restore button, and LinkedIn's hardening.

**Left to the builder:**
- The exact words on the unattended list, inside the three groups in §6.1, and how a skipped message is reported from the email channel to the inbox.
- How three connection failures in a row are counted, from the action log as `failures` is today.
- The JSON shape of a lead's contact reason and verdict, and the sentences shown for each.
- The wording the verification step looks for, the prompt, and which map fields carry an operating status.
- How unreviewed, unsent steps are found when the setting is turned off.
- Whether a lead with no website is scored without a site check; `scoring` decides.
- How the nightly pass for the registry and sign-in databases is run inside `internal/host`.
