# Your own mail server

This guide sets up one mail server on a machine you rent. It carries your company's own mail and your agents' outreach mail, each from its own domain ([§10](#10-company-mail-and-outreach-mail-on-one-server)). It is optional: an agent that sends through Gmail or another mailbox works without it ([PRD-v2 §9.4](../PRD-v2.md#94-three-ways-to-send-chosen-per-bot)).

You do every step yourself, in a web browser, a terminal connected to the rented machine, and your domain's DNS settings. You never edit a file in the Outreach folder.

**Nobody but you logs in to your mail server.** No part of Outreach, and no agent or worker that builds or runs it, ever does. Your agents reach it only the way any email program does: each mailbox signs in with its own password to send (SMTP) and to read replies (IMAP). The administrator password stays with you. Outreach also reads your domains' public DNS records and looks your server's address up on public blocklists; neither needs a login.

Every name, address and password below is a placeholder. `example.com` stands for your company domain, `example.net` for your outreach domain, `mail.example.com` for your server's name and `192.0.2.10` for its address. Use your own.

## What you will end up with

- One rented Linux machine running **Stalwart**, an open-source mail server, named `mail.example.com`, at `192.0.2.10`. It keeps that one name and one reverse name, under your company domain.
- **Your company domain**, `example.com`, with the mailboxes your people use, such as `info@example.com`. They are never added to Outreach.
- **One outreach domain for each agent**, such as `example.net`. Two different businesses never share a domain.
- **3 mailboxes on each outreach domain** to start, such as `anna@example.net`, `ben@example.net` and `chris@example.net`.
- Each outreach mailbox added to its agent on the agent's **Settings → Connections** screen, with its domain's preflight passed.
- One limit in Stalwart that holds everything the server sends to 3 messages a minute.

Plan on about two hours, much of it waiting for DNS changes to spread.

## 1. Rent the machine

Any provider will do. Choose a plan that has all of these:

| Need | Why |
|---|---|
| **A fixed IPv4 address** that stays yours while you rent the machine | Receiving servers judge your mail partly by this address. Stalwart needs a static public address [S2]. |
| **At least 2 GB of memory**; 4 GB if the price difference is small | Stalwart's sizing page starts at a 2 GiB host. At its default settings its memory limits add up to about 1.4 GiB on a small server whose mailboxes are small, and to about 2.4 GiB if its large-account caches fill [S3, S4]. |
| **Port 25 open in both directions** | Mail between servers travels on port 25 [S2]. Many providers block it on new accounts. Ask support before you pay, and keep their answer. |
| **A reverse name you can set** for the address (also called reverse DNS or PTR) | Receivers check that the address names your server. Only the provider of the address can set it; your domain's DNS cannot [S5]. Look for it in the provider's control panel, or ask support. |
| **A recent Debian or Ubuntu** | Stalwart's installer runs on Linux, macOS and FreeBSD [S2]; a plain Linux server is the simplest. |
| **Outgoing HTTPS allowed** | The installer downloads Stalwart from GitHub [S2]. |

Write down the machine's IPv4 address. The rest of this guide calls it `192.0.2.10`.

If the provider has a firewall, allow incoming connections on these ports:

| Port | For |
|---|---|
| 22 | Your own login, to install Stalwart (step 3) |
| 25 | Mail from other servers |
| 443 | The web admin, and the server's certificate |
| 587 | Your agents sending mail |
| 993 | Your agents reading replies |
| 8080 | The setup page only; close it again in step 4.2 |

## 2. Buy the domains and point them at the server

### 2.1 One outreach domain per agent

Buy one outreach domain for each agent that will send from this server, from any domain seller. Never use your company domain: a problem with cold email should never touch the address your customers already write to, and Outreach refuses to send from it once it is named at install ([install.md](../guide/install.md)). §10 says more.

### 2.2 Give the server a name

In the DNS settings of your **company domain** (`example.com` here), add an **A record**:

| Type | Name | Value |
|---|---|---|
| A | `mail.example.com` | `192.0.2.10` |

`mail.example.com` is now the server's name. Every domain on the server, your outreach domains included, uses this same name for its mail.

### 2.3 Set the reverse name

In the **machine provider's** control panel, set the reverse name of `192.0.2.10` to `mail.example.com`. It must match the A record exactly: the preflight checks that the address names the server, and that the name leads back to the address. One address has only one reverse name, so the server keeps this one, under your company domain, whatever domains it serves.

DNS changes take from a few minutes to a day to appear everywhere. Carry on with step 3 meanwhile.

## 3. Install Stalwart

Every fact about Stalwart in this guide was checked against its official documentation on 17 November 2026, when its newest release was v1.1.1 [S7]. Step 4.5 was checked on 12 December 2026, when it was v1.2.4 [S13]. Each one names its source in square brackets; the [sources](#sources) are listed at the end. If a screen looks different, follow Stalwart's own page.

### 3.1 Is it free?

Yes, for everything this guide uses. Stalwart's Community edition is open source under the AGPL-3.0 licence and needs no subscription [S1, S6]. A paid Enterprise edition adds features for large and multi-tenant setups, such as tenants, AI spam classification and stored telemetry [S1]. DKIM signing, the web admin and certificates from Let's Encrypt are in the Community edition [S6], and it can host mail for any number of domains [S1]. Nothing here needs a licence key.

### 3.2 Run the installer

Log in to the machine with the details your provider gave you. On a Mac or Linux computer, open Terminal and type `ssh root@192.0.2.10`. Then paste these two lines, one at a time [S2]:

```sh
curl --proto '=https' --tlsv1.2 -sSf https://get.stalw.art/install.sh -o install.sh
sudo sh install.sh
```

When it finishes it prints `Finish setup at: http://<host>:8080/admin` [S2].

Stalwart starts in a setup mode and prints a temporary administrator account: the user name `admin` and a random 16-character password. To see it again, paste [S2]:

```sh
sudo journalctl -u stalwart -n 200 | grep -A8 'bootstrap mode'
```

A new temporary password is made each time the server starts in setup mode, so use the most recent one [S2].

### 3.3 The setup wizard

1. Open `http://192.0.2.10:8080/admin` in your browser. It must start with `http://`, not `https://` [S2].
2. Sign in as `admin` with the temporary password.
3. The wizard asks for the **server hostname** and the **first mail domain** [S8]. Enter `mail.example.com` and your company domain, `example.com`.
4. If it offers to manage your DNS through your DNS provider, **don't choose a provider**. You will add the records by hand in step 5. When records are added by hand, Stalwart makes each domain's DKIM keys once and never changes them [S9], so the record you publish stays the one the preflight checks.
5. Create the permanent administrator account the wizard asks for [S8]. Choose a long password and keep it in your password manager. **No one else needs it: not Outreach, and not any agent.**
6. When the wizard has finished, restart the server [S2]:

   ```sh
   sudo systemctl restart stalwart
   ```

After the restart Stalwart opens its mail ports and the web admin on port 443, and gets a certificate from Let's Encrypt [S8]. That needs the A record from step 2.2 to be in place. From now on the web admin is at `https://mail.example.com/admin` [S8].

## 4. Make the server ready for your agents

Do these in the web admin, `https://mail.example.com/admin`, signed in as your administrator.

### 4.1 Open port 587 for sending

Outreach sends on port 587 with STARTTLS, as it does with Gmail. Stalwart does not open 587 by default; it opens 25, 465, 993 and a few others [S10].

1. Open **Settings › Network › Listeners** and create a listener [S10]:
   - **Name:** `submission`
   - **Protocol:** SMTP
   - **Bind address:** `[::]:587`
   - Leave the TLS and implicit-TLS options unset. A listener set this way offers STARTTLS [S10].
2. Restart the server with `sudo systemctl restart stalwart`. Listener changes apply only after a restart [S10].

### 4.2 Close the setup page

Stalwart advises removing the plain-HTTP listener on port 8080 before real use [S2]. In **Settings › Network › Listeners**, delete the `http` listener on port 8080 [S10], restart the server, and close port 8080 in the provider's firewall.

### 4.3 Add the outreach domains

For each outreach domain (`example.net` here), open **Management › Domains › Domains** and create a domain with that name; the name is the only field you must fill in [S11]. Leave its DNS management manual, for the reason in step 3.3. Stalwart makes the domain's DKIM keys when you add it [S9, S11].

### 4.4 Add 3 mailboxes per outreach domain

Your company domain's mailboxes are yours to add as you like; Outreach never uses them. For each outreach mailbox, open **Management › Directory › Accounts** and create an account [S12]:

- **Name:** the part before the `@`, such as `anna`. Stalwart builds the address from the name and the domain [S12].
- **Domain:** the agent's outreach domain, such as `example.net`.
- **Password:** a long random password, different for each mailbox. The mailbox signs in with its full address, such as `anna@example.net` [S12], and this password.

Use people's first names, not words like "sales" or "outreach". Keep each password in your password manager: you paste it into the agent in step 6, and Outreach never shows it again.

Three mailboxes per outreach domain are enough: the whole server sends at most 20 messages a day to leads (§8), so more mailboxes add nothing.

### 4.5 Hold the server to 3 messages a minute

Some hosting providers allow only a few messages a minute from a rented machine, and every mailbox that has a message due may send at the same moment. One limit in Stalwart holds everything the server sends, company mail and delivery reports included, to 3 messages a minute. Outreach also spaces its own sends 30 seconds apart, but only Stalwart sees all of the server's mail.

1. Open **Settings › MTA › Rates & Quotas › Outbound Rate Limits** [S13, S14] and create a new rate limit.
2. Fill in its fields [S14]:
   - **Description:** a name for it, such as `Everything, 3 a minute`.
   - **Key:** choose none of the keys (MX Host, Remote IP, Local IP, Sender, Sender Domain, Recipient Domain). With no key, one counter covers every delivery from the server [S13].
   - **Match:** leave it as it is. Its default, `true`, applies the limit to every message [S14].
   - **Rate:** count `3`, period one minute (`60000` if it asks in milliseconds) [S13, S14].
   - **Enable:** on, the default [S14].
3. Save it.

**A message over the limit is not lost.** Stalwart puts it back in its queue with the status *Rate limited* and sends it as soon as the limit allows. It does not count as a failed attempt [S13]. At 20 outreach messages a day and your company's own mail, a message waits a minute or two at most. Each time it happens, Stalwart's log records a `delivery.rate-limit-exceeded` or `queue.rate-limit-exceeded` event [S13].

## 5. Publish the DNS records

Stalwart shows the records each domain needs: open **Management › Domains › Domains**, open the domain's menu, and choose **View Zone File** [S5, S11]. It lists more records than the preflight checks, such as MTA-STS, TLS reporting, SRV and autoconfiguration records [S5]. Those are optional.

The five below are the ones the preflight checks, and **every outreach domain needs all five**. Add them in the DNS settings of each outreach domain. Your company domain needs the same MX, SPF, DKIM and DMARC records, so its own mail is delivered well; the preflight does not check it. The examples are for `example.net`; for another domain, change only the domain part and keep `mail.example.com` and `192.0.2.10` as they are.

| Check | Type | Name | Value |
|---|---|---|---|
| **MX** | MX | `example.net` | `10 mail.example.com.` |
| **SPF** | TXT | `example.net` | `v=spf1 ip4:192.0.2.10 -all` |
| **DKIM** | TXT | `<selector>._domainkey.example.net` | `v=DKIM1; k=rsa; p=<public key from the zone file>` |
| **DMARC** | TXT | `_dmarc.example.net` | `v=DMARC1; p=none` |
| **PTR** | set at the machine provider (step 2.3) | `192.0.2.10` | `mail.example.com` |

What each one is for:

- **MX** tells the world which server receives mail for the domain. Without it, replies to your agents are not delivered [S5].
- **SPF** says which address may send for the domain. Write the server's address out as `ip4:192.0.2.10`, as above, even though Stalwart's zone file suggests `v=spf1 mx -all` [S5]: the preflight looks for the server's address in the record. A domain may have only **one** SPF record [S5]; if your domain seller added one, replace it.
- **DKIM** lets receivers check that a message really came from your server, unchanged. Stalwart makes two keys per domain, one RSA and one Ed25519, and signs every message with both; a receiver that cannot check Ed25519 checks the RSA signature instead [S9]. Copy **both** DKIM records from the zone file exactly. The part before `._domainkey` is the **selector**, built from a version, the key type and a date, such as `v1-ed25519-20260101` [S9]. Write down the selector of the **RSA** key: the preflight asks for it.
- **DMARC** tells receivers what to do with mail that fails SPF and DKIM. Stalwart suggests starting with `p=none`, which asks receivers only to watch [S5]. The preflight checks that a DMARC record exists.
- **PTR** is the reverse name from step 2.3. The preflight checks that `192.0.2.10` names `mail.example.com`, and that `mail.example.com` leads back to `192.0.2.10`.

## 6. Add the mailboxes to the agent

Sign in to Outreach, choose the agent in the agent switcher at the top of the sidebar, and go to **Settings → Connections**.

1. **The mail server.** In the mail-server panel, enter the server's name, `mail.example.com`, and its address, `192.0.2.10`. Every agent that uses this server gets the same two values.
2. **Each mailbox.** Under **Add a mailbox**, choose **Your own mail server**, then enter:
   - the address, such as `anna@example.net`;
   - the mailbox's password from step 4.4;
   - if the form asks for them, the sending server `mail.example.com:587` and the reading server `mail.example.com:993`.

   Press **Test connection**. It signs in and sends nothing. When it works, add the mailbox. The password is stored inside that agent and is never shown again.
3. Repeat for every mailbox on that agent's outreach domain. Each agent gets only its own domain's mailboxes.

Never add a mailbox at your company domain. Outreach refuses it: *This is your company's domain. Outreach never sends from it. Use a mailbox on a separate outreach domain.* The Connections screen shows the company domain the install was given.

A new own-server mailbox shows as **not ready**, and sends nothing, until its domain has passed the preflight.

## 7. Run the preflight

The preflight runs once per domain, on the same screen.

1. **Check the records.** Enter the RSA selector from step 5 if asked, and run the check. It reads the five records from public DNS and names, in plain words, each one that is missing or wrong. Fix any that fail at your domain seller or machine provider, wait a few minutes, and check again.
2. **Send a test.** Type an address of your own that no agent will ever write to, such as a personal mailbox, and press **Send a test**. The agent sends one short message through your server. A test can go only to an address you type, never to a lead or an address on the do-not-contact list, and at most once an hour per domain.
3. **Look at what arrived.** It should be in the inbox, not in spam. Most mail programs can show a message's headers (in Gmail, **Show original**); they should say SPF, DKIM and DMARC **pass**.
4. **Confirm it.** Press **It arrived**. The domain is now ready, and its mailboxes start sending at their next slot.

If the test doesn't arrive, or lands in spam, don't confirm it. Check each record again, and give a new domain a day before you try again.

## 8. The first six weeks

Everything your server sends leaves from one address, `192.0.2.10`, and receivers form their opinion of a new address slowly. Two limits keep your agents within that. You don't set them, and nothing on a screen changes them.

- **The whole server sends at most 20 messages a day to leads.** Every message counts: first contacts, follow-ups and the replies you approve, from every mailbox of every agent on the server. It does not climb. When the day is full, a message waits for the next day, replies first, then follow-ups, then first contacts. Only the preflight test and the alerts Outreach emails to you are outside the count, and they go only to your own addresses.
- **Each mailbox** starts at 5 new contacts a day and rises to its own cap, 30 by default, over 21 days from its first send.

On any day the **lower** limit wins, so with three mailboxes the server's 20 holds almost from the start:

| Week | Each mailbox, new contacts a day, about | Three mailboxes together | The whole server, every message |
|---|---|---|---|
| 1 | 5 to 12 | 15 to 36 | 20 |
| 2 | 13 to 20 | 39 to 60 | 20 |
| 3 | 22 to 29 | 66 to 87 | 20 |
| 4 to 6 | 30 | 90 | 20 |

With three emails to each business, 20 a day is about 6 new businesses a day once follow-ups and replies are flowing. That is on purpose. The **Your mail server** panel on Connections shows how many of today's 20 are used.

In these weeks, watch the free services and the weekly Spamhaus lookup in the go-live runbook ([go-live-email.md §1.5 and §1.6](go-live-email.md#15-free-monitoring-sign-ups)). Your company mail leaves from the same address, so also notice if it starts to land in spam.

## 9. When something goes wrong

- **A mailbox pauses itself** when too many of its messages bounce, too many people ask it to stop, or a receiving server refuses its mail as spam. Only that mailbox stops, and the agent tells you.
- **Every own-server mailbox pauses at once** when a refusal names your server's address, or the daily blocklist lookup finds the address listed. This holds for every agent that uses the server.
- **A paused mailbox sends nothing, not even replies**, until you press **Resume** on the Connections screen. Replies waiting to go out stay visible. Find out what caused the pause before you resume.
- **A mailbox stopped because its login was rejected**: its password changed on the server. Add the mailbox again on the Connections screen with the new password, and press **Resume**.
- **A mailbox stopped because the server refused to send from it**, or because the server could not be reached three times in a row: look at the mailbox and the server in the web admin, then press **Resume**.
- **A refusal that names your server's address, or a blocklist listing,** affects your company mail as well. It is a reason to move outreach to its own server (§10).
- **The server itself** (its queue, logs and disk) is yours to look after, in the web admin. Outreach cannot see inside it, because it never logs in.

## 10. Company mail and outreach mail on one server

### What runs where

| | Company mail | Outreach mail |
|---|---|---|
| Domain | Your company domain, `example.com` | A separate outreach domain, `example.net`, bought for this |
| Mailboxes | `info@`, `support@` and your people | 3 named mailboxes, used only by one agent |
| Server and address | This one Stalwart server, `mail.example.com` at `192.0.2.10` | The same server and the same address |
| Who sends | People, from a mail program | Outreach, through its safety checks |
| Volume | Ordinary business mail between people | At most 20 messages a day, every message to a lead counted |

Each domain publishes its own MX, SPF, DKIM and DMARC records (§5). The server keeps one name and one reverse name, `mail.example.com`, under your company domain. Only the outreach domain's mailboxes are added to Outreach.

### Why the domains are separate

Receivers judge mail by its domain as well as by its address. If people mark cold email as spam, the outreach domain's name suffers, not the one your customers already write to. That is why cold email never comes from your company domain: Outreach is told the company domain at install, and refuses to send from it or to add a mailbox there.

### The risk you accepted

The two domains share one address. Receivers judge mail partly by its address, so if outreach mail is reported as spam or the address is put on a blocklist, your company mail is delivered worse too. Hosting providers also often advise against sending to people who did not ask for mail, and one could act against the machine. You accepted both, for a start at low volume. What keeps it small:

- the ceiling of 20 messages a day (§8), and each mailbox's slow start;
- a person reads and approves every email, unless you turned on **Send without my review**, and only verified leads are drafted;
- a mailbox pauses itself on bounces, stop requests or refusals, and only you can resume it;
- Outreach looks the address up on public blocklists every day, and a listing pauses every own-server mailbox;
- the limit of 3 messages a minute (§4.5).

### What to watch

| What | Where | How often |
|---|---|---|
| Bounces and stop requests | Outreach, the agent's **Channels** screen | Every day |
| Paused mailboxes and alerts | Outreach, **Needs you**, and the alert emails | Every day |
| Spam rate and compliance status for both domains | Google Postmaster Tools | Weekly |
| Filter result, complaints and blocks for the address | Microsoft SNDS | Weekly |
| Complaint reports | Yahoo's feedback loop, by email | As they come |
| A blocklist listing of the address or the outreach domain | Spamhaus's checker | Weekly in the first month |
| Company mail landing in spam | Your own people, and replies from customers | Always |

[go-live-email.md §1.5 and §1.6](go-live-email.md#15-free-monitoring-sign-ups) says how to sign up for each, and why their charts may stay empty at this volume.

### When outreach moves to its own server

Move it when any one of these happens:

- you want to send more than 20 a day: more needs its own server first;
- the address is on any blocklist;
- a mailbox pauses because a receiving server refused its mail as spam, refused mail from your server, or found your server on a blocklist;
- Postmaster Tools shows a spam rate that keeps rising or a compliance status of **Needs work**, or company mail starts to land in spam;
- any warning from your hosting provider.

### How to move it

1. Rent a second machine and follow this guide on it for the **outreach domain only**: give it a name under the outreach domain, such as `mail.example.net`, with its own reverse name (§2), install Stalwart (§3), and add the outreach domain, its mailboxes and the limit of 3 a minute (§4).
2. In the outreach domain's DNS, point the MX record at the new server, put the new address in the SPF record, and replace the DKIM records with the new server's (§5).
3. In Outreach, on the agent's **Settings → Connections**, change the mail server's name and address, add the mailboxes again with their new passwords, and pass the preflight again (§6, §7).
4. When the preflight passes, delete the outreach domain and its mailboxes from the first server. That server keeps your company mail.

The ceiling stays 20 a day at the new address.

## Sources

Every fact about Stalwart above cites one of these. S1 to S12 were read on **17 November 2026**, and S13 and S14 on **12 December 2026**.

| | Source | What it supports |
|---|---|---|
| S1 | [Enterprise edition](https://stalw.art/docs/server/enterprise/) | Two editions on one binary; Community needs no subscription; the Enterprise-only features; any number of domains |
| S2 | [Install on Linux, macOS and FreeBSD](https://stalw.art/docs/install/platform/linux/) | The install commands; root and outgoing HTTPS needed; a static public address and port 25 open both ways; the temporary `admin` account and the command that shows it; the setup page on port 8080 over plain HTTP; `systemctl restart stalwart`; removing the port-8080 listener before real use |
| S3 | [System requirements](https://stalw.art/docs/install/requirements) | Memory limits at the defaults on a 2 GiB host; the large-account caches stay empty without large accounts |
| S4 | [Sizing memory](https://stalw.art/docs/performance/memory) | 2429 MiB of limits at every default; 1405 MiB on a small host whose large-account caches stay empty |
| S5 | [DNS records](https://stalw.art/docs/install/dns/) | MX, SPF (`v=spf1 mx -all`; one record per domain), DKIM, DMARC (start with `p=none`) and the optional records; reverse DNS is set by the address's provider; **View Zone File** under Management › Domains › Domains |
| S6 | [Compare editions](https://stalw.art/compare) | Community under AGPL-3.0; DKIM signing, the web admin and ACME certificates included in Community |
| S7 | [Stalwart on GitHub](https://github.com/stalwartlabs/stalwart) and its [releases](https://github.com/stalwartlabs/stalwart/releases) | Licensed under AGPL-3.0 or a commercial licence; v1.1.1, released 16 November 2026 |
| S8 | [Get started](https://stalw.art/docs/install/get-started) | Setup mode on port 8080; the wizard asks for the hostname and first domain and creates the permanent administrator; after a restart, mail ports and HTTPS on 443 with a Let's Encrypt certificate; the web admin at `https://<hostname>/admin` |
| S9 | [DKIM](https://stalw.art/docs/mta/authentication/dkim/) and [DKIM key rotation](https://stalw.art/docs/domains/dkim-rotation) | One RSA and one Ed25519 key by default, both signing; the selector format; with DNS managed by hand, keys are made once and never rotated |
| S10 | [Listeners](https://stalw.art/docs/server/listener/) | The default listeners (25, 465, 993, 995, 4190, 443, 8080), without 587; a `submission` listener on `[::]:587` offering STARTTLS, under Settings › Network › Listeners; changes apply after a restart |
| S11 | [Domains](https://stalw.art/docs/domains/) | Creating a domain under Management › Domains › Domains with only a name; DKIM keys made with the domain; View Zone File |
| S12 | [Accounts](https://stalw.art/docs/auth/accounts/) and [Managing accounts](https://stalw.art/docs/auth/accounts/manage) | Creating an account under Management › Directory › Accounts; the name is the part before `@` and the address is derived; the account signs in with its address; the password is set when the account is created |
| S13 | [Outbound rate limits](https://stalw.art/docs/mta/outbound/rate-limit/) and [Stalwart on GitHub](https://github.com/stalwartlabs/stalwart/releases) | Outbound rate limits under Settings › MTA › Rates & Quotas › Outbound Rate Limits; with no key one counter covers every delivery; a delivery over the limit is postponed, not refused, put back in the queue as *Rate limited*, and not counted as a failed attempt; the `delivery.rate-limit-exceeded` and `queue.rate-limit-exceeded` events; the newest release v1.2.4, of 7 December 2026 |
| S14 | [MtaOutboundThrottle](https://stalw.art/docs/ref/object/mta-outbound-throttle/) | The fields of an outbound rate limit: Enable (on by default), Description (required), Key (MX Host, Remote IP, Local IP, Sender, Sender Domain, Recipient Domain), Match (default `true`), and Rate as a count over a period |
