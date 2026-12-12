# Go live with email

This is how you send an agent's first real email. Follow the parts in order. Until you finish part 2, nothing an agent writes reaches anyone but you.

Every step is done in Outreach's own screens, which you open at your own address and sign in to, or on a provider's own web page. You never open a file in the Outreach folder or type a command on the server that runs Outreach, except to copy a backup off it, which the install guide describes. Nobody but you logs in to your mail server: not Outreach, not an agent, not anyone who builds or runs it.

Every name and address below is a placeholder. `example.com` is your company domain, `example.net` your outreach domain, `mail.example.com` your mail server's name and `192.0.2.10` its address. Use your own.

**Before you start** you need:

- Outreach installed and running, with your company domain named at install ([install.md](../guide/install.md)).
- Your mail server set up by [mail-server.md](mail-server.md), with 3 mailboxes on your outreach domain, all added to the agent on its **Settings → Connections** screen.
- The agent's model connected, and **Settings → Your profile** filled in: your name, business name and business address end every email, followed by the opt-out line, and drafting waits until they are set.

Choose the agent in the agent switcher at the top of the sidebar. Steps that name a screen mean that agent's screen unless they say **All agents**.

## 1. Check the setup

### 1.1 The time zone

The agent sends only inside its working hours. They start as **Local**, which on a server means the server's own zone, often UTC, not yours.

1. Open **Settings → Sending → Working hours**.
2. In **Timezone**, type the zone by its name, such as `America/New_York` or `Europe/London`. For a campaign to the US, use a US zone, so the emails arrive in the recipients' working day.
3. Check **From**, **Until** and **Days**, and press **Save working hours**.

### 1.2 The company domain

Open **Settings → Connections**. Under **Add a mailbox** it says *Your company's domain is example.com, set at install.* Outreach never sends from that domain or any name under it, and refuses to add a mailbox there.

If it says *No company domain is set at install*, set it as [install.md](../guide/install.md) describes before you go on.

### 1.3 DNS for each sending domain

On **Settings → Connections**, the **Your mail server** panel lists **Domain checks** for each domain your mailboxes use. Every check must show **Found**, and the test message must show **Arrived**. If one shows **Not found**, fix that record as [mail-server.md §5](mail-server.md#5-publish-the-dns-records) says, then press **Check again**.

Only your outreach domain belongs here. Your company domain's mailboxes are never added to Outreach.

### 1.4 The mail server's limit of 3 a minute

Your mail server itself must hold every message it sends to 3 a minute, company mail included. You set this once in its web admin, as [mail-server.md §4.5](mail-server.md#45-hold-the-server-to-3-messages-a-minute) describes. Check that the limit is there and enabled.

### 1.5 Free monitoring sign-ups

Three free services show how the big mailbox providers see your mail. Sign up for all three now: each takes days to show anything.

**Google Postmaster Tools** shows how Gmail sees mail from a domain [G1, G2].

1. Sign in to Postmaster Tools at <https://postmaster.google.com> with any Google account.
2. On **Manage Domains**, press **Add new domain**, enter your **outreach domain**, and press **Create**.
3. Open the domain's **More options**, choose **Verify domain**, and copy the TXT or CNAME record it shows. Add it in your outreach domain's DNS, return, and press **Verify**. Verification usually takes minutes [G1].
4. Do the same for your **company domain**, so you see if company mail starts to suffer.

It shows the **Compliance status** (whether your mail meets Gmail's sender rules), the **Spam rate** (the share of your messages Gmail users marked as spam), authentication, encryption and delivery errors [G2]. Data is updated about once a day [G2]. Google is retiring the old domain and IP reputation dashboards [G3], so watch the spam rate and the compliance status instead.

**Microsoft SNDS** shows how Outlook.com sees mail from your server's address [M1, M2].

1. Sign in to SNDS at <https://substrate.office.com/ip-domain-management-snds/snds> with a Microsoft account.
2. Request access for the single address `192.0.2.10`.
3. SNDS sends the authorisation email to an address it finds from the address's reverse name: `postmaster@` or `abuse@` at that domain [M2]. Your server's reverse name is under your company domain, so create `postmaster@example.com` on your mail server first (a mailbox or an alias you read), then choose it and click the link in the email.

It shows, for each day, how many messages came from the address, the share Outlook's filter judged spam as a colour (green under 10%), how many recipients marked mail as junk, and whether the address is blocked [M2]. Access no longer needs renewing [M1].

**Yahoo's Complaint Feedback Loop** sends you a report each time a Yahoo user marks one of your messages as spam [Y1].

1. Open <https://senders.yahooinc.com/complaint-feedback-loop/> and press **Enroll Now**.
2. Create your sender profile, add and verify your outreach domain, and enrol it [Y1]. It works only for mail signed with DKIM, which your server already does.
3. Have the reports sent to an address of your own that no agent reads, such as `postmaster@example.com`.

**An empty chart is normal.** At 20 messages a day, most of them not to Gmail, Outlook or Yahoo, these services may show nothing for weeks. Google leaves out data on days of low volume [G1, G2], and SNDS may show nothing for an address that sent fewer than 100 messages to Outlook.com that day [M2]. An empty chart means too little mail to measure, not a problem. What matters is anything that does appear: a spam rate above zero, a **Needs work** in the compliance status, a yellow or red day in SNDS, or any Yahoo report.

### 1.6 A Spamhaus lookup, weekly for the first month

Open Spamhaus's **IP & Domain Reputation Checker** at <https://check.spamhaus.org> and enter `192.0.2.10`, then your outreach domain. It says whether either is on one of Spamhaus's blocklists, why, and what to do about it [S1].

Do this before the first real send, then once a week for the first month. Outreach already checks the address against public blocklists each day and pauses every own-server mailbox if it finds it listed; this lookup also shows Spamhaus's reason, and its checks of the reverse name and the server's greeting [S1].

If either is listed, stop sending (part 4) and read [mail-server.md §10](mail-server.md#10-company-mail-and-outreach-mail-on-one-server): a listing means outreach moves to its own server.

### 1.7 A backup exists

1. Open the agent's **System** screen. Under **What runs, and when**, the job `system.backup` has a time under **Last ran**. It runs each night and keeps the last 7 copies of the agent's data, inside the server's own storage.
2. Open **All agents → Account** and press **Download the do-not-contact list**. Keep the file. It lists everyone who asked never to be contacted.
3. Copy a full backup off the server and keep it somewhere safe, as [install.md, On a server, or behind Dokploy](../guide/install.md#on-a-server-or-behind-dokploy) describes. The nightly copies protect against a bad upgrade, not against losing the server. The same section says how to restore one.

### 1.8 The cost field

After the agent's first model call, open **Costs**. Each row shows an amount in dollars. If it says **cost unknown**, your model provider did not report a cost, and the daily budget cannot count those calls. Choose another model under **Settings → Sending → The model** before you go on.

### 1.9 The alert address

On a server, nothing pops up on your screen, so alerts are emailed to you.

1. Open **System → Email me when something needs me**.
2. Enter an address of your own in **Your address** and press **Save**. Use an address no agent ever writes to.
3. Press **Send a test alert**. It should say *A test alert went to …*, and the email should arrive within a few minutes.

   If it says *The test alert is on Needs you* instead, no mailbox could send it, or an alert email already went in the last hour. Check that a mailbox on Connections is not paused, and try again an hour later.

Alerts leave from one of the agent's own mailboxes. If every mailbox is paused, alerts show only in Outreach, on **Needs you**.

### 1.10 "Send without my review" is off

Open **Settings → Sending → Approval**. **Send without my review** must be off. The page header says *Every email waits for you in Approvals.*

- **Off**, the default: every email and every reply waits for you in **Approvals**. Nothing goes out until you approve it.
- **On**: once a campaign has had 20 sequences in a row approved without an edit, its emails go out without waiting for you, after an automatic check of their facts. Replies to people who wrote in always wait for you.

Leave it off for at least the first weeks. Reading every draft is how you learn what the agent writes and what your profile is missing. Either way, the caps, the working hours, the do-not-contact list and the ceiling of 20 messages a day per mail server still hold.

### 1.11 How leads are verified

Before an agent drafts to a lead, it checks that the business is real and still operating: its own website, the public record of its domain, its mail servers, and a web search. Each lead gets a verdict, shown on its page under **Verification** with the reason and the pages it relied on:

- **Verified**: the business looks real and open. It may be drafted.
- **To check** (unsure): the agent could not tell, for example because the lead has no website. Nothing is drafted. **Needs you** lists it as one of the *leads to check*.
- **Rejected**: the business looks closed, parked or not the one the source named. It is not contacted.

For a lead to check, open its page, read the reason and the sources, and look at its website yourself. Press **It's real** if you would write to it, or **Skip it** if not. Only **It's real** lets it be drafted. If a rejected lead is wrong, **It's real** overrides that too.

The web search asks two search engines, DuckDuckGo and Brave, at most 3 questions per lead. Those engines do not allow automated searches; you accepted that risk. If they block the search, verification carries on without it.

## 2. Dry run to yourself

You need two more addresses you control, at a free-mail provider such as Gmail, that you never want an agent to write to for real. A stop request puts an address on the do-not-contact list **for good**, and one sent from a business domain would block that whole domain.

1. **Create a campaign of its own** under **Campaigns → New campaign**: segment A, **Minimum score** 0, **New leads a day** 1, no places or categories, and one step whose brief is something like "A two-sentence test message. Say nothing about the recipient." Set its status to active.
2. **Add the lead by hand** under **Leads**: a name, your first free-mail address as **Email**, no website, **Country** US, and segment A.
3. **Say it is real.** With no website, the lead becomes a lead to check: it shows **To check** on its page and is listed on **Needs you**. Open it and press **It's real**.
4. **Approve it.** Within the hour it is enrolled and its email drafted. Open **Approvals**, read it, and press **Approve 1 email**. It goes at the next free time inside working hours.
5. **Check what arrived:**
   - it is from your outreach mailbox, never from your company domain;
   - it is plain text, with no images or tracked links;
   - it ends with your name, business name, business address and the line *If you'd rather not hear from me, reply with "stop" and I won't contact you again.*
6. **Reply "interested"** (for example "Sounds good, can we talk next week?"). Within a few minutes the sequence stops, **Needs you** counts a hot lead, and a drafted answer waits in **Approvals**. You don't have to send it.
7. **Test a stop.** Add a second lead the same way with your second free-mail address, press **It's real**, approve it, and when its email arrives reply "stop". The lead's page shows **Do not contact**, and the stop count on **Channels → Bounces and stop requests** goes up.
8. **Test the unsubscribe button.** If your mail program shows an **Unsubscribe** link next to the sender on a message from the first test lead, use it. That lead is on the do-not-contact list too.
9. **Pause the dry-run campaign.**

## 3. First real campaign

One city, one category, **US only**, **New leads a day** 5. On the campaign screen, type the city in **Town or city**, choose the country, press **Find**, add one category (such as `amenity=dentist`), and keep the standard three emails (day 0, day 4, day 10).

Read every draft before pressing **Approve all 3 emails**. Edit or reject anything you would not have written yourself; your edits show what the profile is missing. Approving a sequence approves all its emails: the first goes at the next free time, the others on day 4 and day 10, unless the lead replies or asks to stop.

Your mail server sends at most **20 messages a day to leads**, counting every agent, every follow-up and every reply you approve. A message over that waits for the next day. With three emails a sequence, that is about 6 new businesses a day once follow-ups are flowing. **Emails to leads today**, in the **Your mail server** panel on **Settings → Connections**, shows how many of today's 20 are used.

## 4. Every day

1. **Needs you** (in **All agents** and on the agent's **Overview**): drafts waiting, hot leads, leads to check, and anything the agent could not decide.
2. **Channels → Bounces and stop requests, last 14 days.** These are the only early warnings a mailbox gives. If they climb, stop and look at the drafts and the leads.
3. **Channels → Sends of unknown outcome.** A send whose outcome is unknown (the connection dropped after the message was handed over) is never retried. Look in that mailbox's Sent folder, then press **It went out** or **It did not**.
4. In the first month, once a week: the Spamhaus lookup (1.6), and a look at Postmaster Tools, SNDS and any Yahoo report (1.5).

## 5. If something looks wrong

- **Pause sending**, on the agent's **Overview**, stops that agent at once. Nothing new is drafted or sent until you press **Resume**; replies and opt-outs are still read.
- **A mailbox paused itself.** **Settings → Connections → Mailboxes** shows it paused and why, and an alert tells you. A paused mailbox sends nothing, replies included, until you press **Resume** beside it. Find the cause first:

  | The reason it gives | What to do |
  |---|---|
  | Too many of its messages bounced | Look at the leads it wrote to and where their addresses came from |
  | Too many people asked it to stop | Read the drafts it sent; tighten the campaign or the profile |
  | A receiving server refused its mail as spam or blocklisted | Read the refusal in the alert; do the Spamhaus lookup |
  | A receiving server refused mail from your mail server | Every own-server mailbox paused. Do the Spamhaus lookup, and read [mail-server.md §10](mail-server.md#10-company-mail-and-outreach-mail-on-one-server) |
  | Your mail server is on a public blocklist | Every own-server mailbox paused, and your company mail is affected too. Outreach moves to its own server ([mail-server.md §10](mail-server.md#10-company-mail-and-outreach-mail-on-one-server)) |
  | Its mail server rejected the login | Its password changed. Add the mailbox again on Connections with the new password, then press **Resume** |
  | Its mail server refused to send from it | Check the mailbox in your mail server's web admin |
  | Its mail server could not be reached three times in a row | Check that your mail server is running |

- **Email stopped on the Channels screen.** Press **Resume email** there once the cause is fixed.
- **A job keeps failing.** **System → Recent failures** says which and why, and a job that gives up raises an alert.
- **Every action an agent takes on a lead** is listed on that lead's page.

## Sources

Every outside fact above cites one of these. All were read on **12 December 2026**.

| | Source | What it supports |
|---|---|---|
| G1 | [Set up Postmaster Tools](https://support.google.com/mail/answer/9981691?hl=en) | Signing in with a Google account; **Manage Domains**, **Add new domain**, **Create**; **More options → Verify domain** with a TXT or CNAME record and **Verify**; verification within about 10 minutes; data missing on days of low volume; data only for mail to personal Gmail accounts |
| G2 | [Postmaster Tools dashboards](https://support.google.com/mail/answer/14668346?hl=en) | The dashboards: Compliance status, Spam rate, reputation, Feedback loop, Authentication, Encryption, Delivery errors; data updated within about 24 hours; data left out on low-volume days; the states Compliant, Needs work and No data found |
| G3 | [The deprecation of the old Postmaster Tools interface](https://support.google.com/mail/answer/16594218?hl=en) | Version 2 keeps every dashboard except Domain and IP Reputation, which are retired |
| M1 | [Outlook.com Smart Network Data Services](https://substrate.office.com/ip-domain-management-snds/snds) | Sign in with a Microsoft account and request access for your addresses; the new portal replaces the old one; access no longer needs reattesting (announcement of 22 September 2026) |
| M2 | [SNDS FAQ](https://substrate.office.com/ip-domain-management-snds/SNDS/FAQ) | Authorisation by email to `postmaster@` or `abuse@` at the domain of the address's reverse name, or to addresses in its RDAP record; the data per address: volume, filter result (green below 10% spam), complaint rate, blocks; no traffic data for an address that sent fewer than 100 messages that day |
| Y1 | [Yahoo Complaint Feedback Loop](https://senders.yahooinc.com/complaint-feedback-loop/) | A report in ARF each time a recipient marks a message as spam; DKIM-signed mail only, enrolled by domain; create a sender profile, add and verify the domain, enrol it; **Enroll Now** |
| S1 | [Spamhaus Reputation Checker: troubleshoot your listing](https://www.spamhaus.org/resource-hub/ip-and-domain-reputation-checker/spamhaus-reputation-checker-troubleshoot-your-listing/) | The free IP & Domain Reputation Checker at check.spamhaus.org: checks an address or domain against Spamhaus's blocklists, explains a listing and how to request removal; checks the reverse name and the server's greeting |
