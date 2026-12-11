# Go live with email

This is how you send the agent's first real email. Follow the parts in order. Until you finish part 3, nothing the agent writes reaches anyone but you.

It assumes outreach is already installed and running ([install.md](install.md)). Every address below is a placeholder: use your own.

## 1. Before you start

1. **Create the alias the agent sends from**, such as `outreach@yourbusiness.example`. Use a Gmail address or an alias on your Google Workspace domain: Gmail stops sending as third-party addresses (Yahoo, Outlook and the like) in January 2027. In Gmail, open **Settings → See all settings → Accounts and import → Send mail as → Add another email address**, then confirm the link Gmail sends.
2. **Send one email from the alias by hand** to another address you own, and check it arrives from the alias. If this does not work, the agent cannot do it either.
3. **Turn on 2-Step Verification** on the Google account that owns the alias. App passwords need it. They are not offered if 2-Step Verification uses only security keys, if the account is a work or school account that does not allow them, or if Advanced Protection is on.
4. **Create an app password** at <https://myaccount.google.com/apppasswords>. Copy it once; Google does not show it again. Changing your Google password revokes every app password, so make a new one after any password change.
5. **Fill in `secrets.env`** in your data folder (`~/Library/Application Support/Outreach/secrets.env`) and keep it readable only by you:

   ```bash
   chmod 600 ~/Library/Application\ Support/Outreach/secrets.env
   ```

   One `KEY=value` per line:

   | Key | Value |
   |---|---|
   | `OPENROUTER_API_KEY` | Your OpenRouter key |
   | `EMAIL_ADDRESS` | The alias, such as `outreach@yourbusiness.example` |
   | `EMAIL_LOGIN` | The Gmail account that owns the alias |
   | `EMAIL_APP_PASSWORD` | The app password from step 4 |
   | `IMAP_ADDR` | Leave out; defaults to `imap.gmail.com:993` |
   | `SMTP_ADDR` | Leave out; defaults to `smtp.gmail.com:587` |

   Restart outreach so it reads the file (`~/bin/outreach service uninstall`, then `~/bin/outreach service install`).

## 2. In the dashboard

Open <http://127.0.0.1:7878>.

1. **Settings → Your profile.** Fill in your name, business name and business address. They end every email, followed by the opt-out line, and drafting waits until they are set. Add your services. Add past work and prices only if you want drafts to mention them: drafts may state no other facts.
2. **Settings → Sending → The model.** Set a model for each task. Nothing is scored, drafted or classified until you do.
3. **Settings → Sending → The model → Daily budget.** The default is $1.00 a day. When it is spent, drafting waits until tomorrow and the dashboard says so.
4. **Settings → Sending → Working hours.** Check the time zone and hours. The agent sends only inside them, at uneven intervals.
5. **Settings → Sending → Daily caps.** Your first-contact limit each day is the **lower** of two numbers: the ramp (5 a day at first, climbing to 20 over 21 days from the first real send) and the first-contact cap you set here. Lower the cap at any time and it applies at once. During the ramp the Channels screen shows **Ramping up: N of M per day**. Follow-ups and replies have caps of their own.
6. **Settings → Countries.** A new install has cold email on in 5 of the 35 countries: US and IE `on`; CA, AU and NZ `published_only` (only addresses the business published on its own site). GB, SE, NO, FI, FR and HR legally allow email to companies only, but stay `off` until the agent can tell a company from a sole trader (follow-up #61). For BE, EE and PT, and for the current compilation of Australia's Spam Act, read the official source yourself before changing anything. The rules and their sources are in [docs/compliance/email-rules.md](../compliance/email-rules.md); change a country's mode on this screen only after reading its source.
7. **Channels → Test connection.** This logs in to the mailbox and sends nothing. When it says the connection works, click **Turn on email**. Sending, and reading replies, cannot start until you do.

## 3. Dry run to yourself

You need a second address you control. Use a free-mail address, such as a personal Gmail, that you never want the agent to write to for real. The stop test below puts the address it uses on the do-not-contact list **for good**, and a stop sent from a business domain would block that whole domain.

1. **Create a campaign of its own** under Campaigns: no places or categories, segment A, country **US**, minimum score **0**, daily cap 1, and one step whose brief is something like "A two-sentence test message. Say nothing about the recipient." Set it to active.
2. **Add the lead by hand** under Leads: a name, your second address as its email, country **US** (a country whose email mode is not `off`, or the guard blocks the send), and segment A.
3. **Move the lead to Qualified** on its page. Hand-added leads are not scored, and only qualified leads are enrolled. Within the hour it is enrolled and its email drafted.
4. **Approve its sequence** under Approvals. It goes out at the next slot inside working hours.
5. **Check what arrived** at your second address:
   - it is from the alias;
   - it is plain text, with no images or tracked links;
   - it ends with your name, business name, business address and the line *If you'd rather not hear from me, reply with "stop" and I won't contact you again.*
6. **Reply "interested"** (for example "Sounds good, can we talk next week?"). Within a few minutes the sequence stops, a hot-lead alert is counted under Overview → Needs you as an unread alert, and a drafted answer waits under Approvals, marked urgent. You don't have to send it.
7. **Test a stop.** Add a second test lead the same way with a third address of yours, approve it, and when its email arrives reply "stop". Check that the lead's page shows **Do not contact** and that the stop-requests count on the Channels screen goes up.
8. **Pause the dry-run campaign.**

## 4. First real campaign

One city, one category, **US only**, daily cap **5**. Use Find on the campaign screen to look up the city, add one category (such as `amenity=dentist`), and keep the default three steps (day 0, day 4, day 10).

For the first two weeks, **read every draft before approving it**. Edit or reject anything you would not have written yourself. Your edits show what the profile is missing.

## 5. Every day

1. **Overview → Needs you.** Approvals waiting, hot leads, and anything the agent could not decide.
2. **Channels → Bounces and stop requests.** These are the only early warnings the mailbox gives. If they climb, pause and look at the drafts and the leads.
3. **Channels → unresolved sends.** A send whose outcome is unknown (the connection dropped after the message was handed over) is **never retried**. Check your Gmail Sent folder, then click **It was sent** or **It was not sent**.

## 6. If something looks wrong

- **Pause sending**, at the top of every page, stops all sending at once. Nothing goes out until you click **Resume** on the banner. Hunting, checking and drafting carry on, and replies are still read.
- **Email stopped by itself.** If the mail server rejects the login, for example after a password change revoked the app password, the channel stops. Make a new app password, update `secrets.env`, restart, run Test connection, then click **Resume email** on the Channels screen.
- **Replies and sending both stalled.** If the inbox holds a message the agent cannot read, reading stops, and so does sending, because every send re-reads the inbox first. The System screen shows `inbox.poll` failing. Archive that message in Gmail and both start again.
- **Logs** are in `~/Library/Application Support/Outreach/logs/outreach.log`, one JSON object per line:

  ```bash
  tail -f ~/Library/Application\ Support/Outreach/logs/outreach.log
  ```

  Every action the agent takes on a lead is also listed on that lead's page.
