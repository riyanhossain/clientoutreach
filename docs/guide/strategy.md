# Writing a brief and approving a strategy

Every agent works from two things you control: a **brief** that describes the work in your own words, and a **strategy** that sets out who to contact, where to find them, what to check on their website, and what to write.

Nothing hunts for leads, scores them, or drafts emails until you approve a strategy, and an agent never changes its own strategy behind your back.

## 1. Write the brief

When you create an agent during the first run (or with **Add an agent** on the **Agents** screen, under **All agents**), you answer a few short questions to set its initial brief. You can read or rewrite that brief at any time inside the agent's own screens: choose the agent in the agent switcher at the top of the sidebar, then click **Brief** in the left-hand menu.

Under **In your own words**, fill in **The brief** and press **Save brief**. Cover five things in everyday language:

1. **What you offer:** for example, monthly bookkeeping clean-up for small trade businesses.
2. **Who buys it:** for example, independent plumbing and electrical businesses with 2 to 20 staff that do not have an in-house bookkeeper.
3. **Where to look:** the towns, cities, or states you want to work in (such as Austin and Houston in Texas), plus any public member directories or listing pages you want the agent to read (such as `https://example.com/members`).
4. **Proof you can stand behind:** real results, turnaround times, or price ranges you are happy to put in writing (such as a fixed clean-up fee of $600 to $1,200). Leave this out if you have none to cite yet; the agent will not invent any.
5. **What the agent must never say:** promises or claims to avoid (for example, never offer tax filing or legal advice, and never claim past clients in their city).

When saved, the note beside the button says **Saved for this agent only.** Saving updates what this agent reads the next time it proposes a strategy or drafts an email; any strategy already running keeps running as approved until you approve a new version.

Two read-only summaries sit below **The brief**:

- **Starting point:** the one-line direction chosen when the agent was created (marked **Read-only**). Whenever your brief above says something different, your brief wins.
- **Who the agent speaks as:** your name, business name, postal address, booking link, and any past projects or price ranges from your profile. Click **Edit your profile** (or open **Settings → Your profile**) to fill those in. Outbound drafts may state **only** facts written in your brief, on **Your profile**, or quoted from a lead's own website, and every email ends automatically with your name, business, postal address, and the opt-out line.

When your brief and profile are ready, click **Open strategy** at the top of the **Brief** screen (or **Strategy** in the left-hand menu).

## 2. About the web search notice on Strategy

At the top of every agent's **Strategy** screen you will see this notice:

> **Web search is not set up on this agent.** Strategies here find leads through open map data (places and map categories) and specific listing pages you name, and do not offer search phrases.

What that means in plain words:

- Your agent finds leads from **two open map sources, OpenStreetMap and Overture Maps** (using both **Map categories** and **Overture categories** alongside your chosen **Places**), as well as from **specific public listing pages you name** under **Pages to read**. Although the notice mentions map categories in short, strategies can and do use **Overture categories** too.
- **Search phrases** are not offered on screen because Outreach does not ship with automated web search. Why web search is left out, and what each lead source reads and never touches, is explained in the [lead-sources runbook](../runbooks/lead-sources.md).

## 3. Ask for a proposal and read what the agent didn't have

If the agent has no brief yet, the **Strategy** screen shows **No brief yet** and sends you to **Write the brief** first.

Once a brief is saved, ask the agent to plan a first version:

1. Click **Propose a strategy** (either on the **No strategy yet** card, or further down under **Make a new version** beside **Ask the agent for a proposal**).
2. While the planning model works, the screen shows a **Being written** card for the new version. Reload the page after a moment to see the finished proposal.
   - If the card says **Failed to write** instead, it explains why in plain words: for example, no planning model is connected yet or today's model budget is spent. Use **Open Settings**, **Open Connections**, or **Propose again** on that card to fix the problem and retry.

When the proposal finishes, it appears marked **Proposed** under **Email strategy, section by section**, covering:

- **Who to reach**
- **Where to find them** (**Places**, **Map categories**, **Overture categories**, **Search phrases**, and **Pages to read**)
- **What makes a fit, and which kind of evidence** (**Quotes from their own site** or **Website check**)
- **The angles** (one or two ways to open the first email)
- **The steps and days** (one to three emails, starting on Day 0)
- **Daily volume** (how many new contacts a day to aim for, within your mailbox and server limits)
- **When to stop** and **How success is judged**

### Read what the agent didn't have

The planning model reads only your brief, **Your profile**, the agent's goal, the starting-point hint, and the countries where cold email is switched on. Rather than guessing anything you left out, it lists every missing detail in a box above the strategy called **What the agent didn't have for version 1** (or whichever version number it wrote), for example:

- no cities or regions were named in countries where cold email is on;
- no past projects or price ranges were on your profile to back up the offer;
- no booking link was set for interested replies.

From that box you can either follow the links to **Brief** or **Your profile**, add the missing facts, and press **Propose a strategy** again, or click **edit version 1** to adjust the strategy directly.

## 4. Edit a section, or paste a strategy in plain words

You do not have to accept a proposal as written, and you do not have to start from an agent proposal at all. Every way of changing a strategy creates a new **Proposed** version that waits for your approval.

### Edit a version field by field

Click **Edit** on any **Proposed** or **Approved** strategy card (or click **Edit** or **View** beside a past version under **Version history**). That opens **Edit version N**, broken into six parts:

1. **Who to reach:** a plain description of the businesses this agent should write to.
2. **Where to find them:** give at least one lead source:
   - **Places (one town or city per line, with country):** write each place with its country, such as `Austin, Texas, US` or `Dublin, Ireland`. Every place must be in a country where cold email is switched on under **Settings → Countries**; a strategy cannot switch a country on.
   - **Map categories (one per line, such as healthcare=dentist):** OpenStreetMap tags written with `=`, such as `amenity=dentist` or `shop=bakery`. Best for street-front shops, clinics, restaurants, and venues, paired with **Places**.
   - **Overture categories (one per line, such as dental_clinic):** category names from Overture Maps, such as `dental_clinic`, `design_service`, or `home_service`. Best for offices, clinics, agencies, and trade businesses, paired with **Places**. You can fill in **Map categories**, **Overture categories**, or both.
   - **Pages to read (up to 20 listing URLs, one per line):** full web addresses starting with `http://` or `https://` for public pages that list businesses and link to their websites, such as `https://example.com/directory`.
3. **Fit and evidence:** choose what the agent collects from each lead's website:
   - **Quotes from the lead's own site:** reads up to 3 pages on the business's site and keeps word-for-word quotes about what they do, who they serve, and any visible need. Use this for almost any offer, and always when finding leads from **Pages to read**.
   - **Website check:** checks mobile layout, load speed, freshness, and HTTPS. Available only when **Places** are set, and meant for offers about fixing or rebuilding websites.
   - Fill in **What makes a lead a fit on their own site** so scoring knows what to look for on those pages.
4. **The angles:** write **Angle 1**, and optionally **Angle 2** if you want the agent to split new leads between two different opening angles so you can compare replies.
5. **The steps and days:** between 1 and 3 emails. **Step 1 day** must be `0` (sent first); each later step uses a higher day number (such as `4` and `10`) with a short note in **What step 1 says**, **What step 2 says**, and **What step 3 says**. Leave Step 2 or Step 3 blank if you want fewer emails. Any reply or stop request cancels the remaining steps automatically.
6. **Volume, stopping and success:** set **Daily volume (1 to 50)**, **When to stop**, and **How success is judged**. Your mailbox warm-up ramp and server caps still apply on every send, so the agent never exceeds what your mailboxes can safely send that day.

Press **Save as proposed version** (or **Cancel** to go back without saving). If anything cannot be used, such as a place written without its country, a country where cold email is off, or an unrecognised category name, nothing is saved yet; a banner at the top counts the fields that need attention and writes each fix in plain words beside its box.

### Write or paste a strategy in plain words

If you already know your plan and prefer writing prose to filling in boxes, scroll to **Make a new version** on the **Strategy** screen and find **Write or paste a strategy in plain words**.

Type or paste who to reach, which towns and categories or listing URLs to use, what to look for on their sites, how many emails to send on which days, and when to stop, then press **File into sections**. The model files only what you wrote into the strategy's sections without inventing extra places, pages, angles, or steps, notes anything missing under **What the agent didn't have**, and puts the result on screen as a **Proposed** version for you to check.

## 5. Approve, and what approving starts

On a **Proposed** strategy card, you have three choices at the bottom:

- **Discard** sets the proposal aside without running anything (it stays visible in **Version history** as **Discarded**).
- **Edit** opens the form so you can refine any field into a newer proposal.
- **Approve version N** makes this version the agent's active plan.

While an agent has no approved strategy, the **All agents** overview marks it **Planning** (`no approved strategy yet`) and lists **Strategy to approve** under **Needs you**. Pressing **Approve version N** moves the agent out of planning and starts four things in order:

1. **Looks up your places:** the agent resolves each city or region in **Places** to its map boundary, one place per second (any place name the map cannot find is left out).
2. **Creates or updates the campaign:** it sets up the agent's **Email from the strategy** campaign under **Campaigns** with your countries, sources, angles, sequence steps, and daily volume.
3. **Finds leads and reads their sites:** it starts a lead-finding run at once (and repeats once a day), pulling businesses with websites from OpenStreetMap, Overture Maps, and any **Pages to read**, then visiting each business's own website to gather published email addresses and exact quotes (or website-check findings).
4. **Scores and drafts for your review:** each lead is scored from 0 to 100 against your brief and fit rules. Qualified leads with a published email address (that are not on the do-not-contact list or held by another of your agents) are enrolled up to your daily volume, and their drafted email sequences wait for you under **Approvals**.

## 6. What a new version changes for sequences already approved

You can propose, edit, or paste a new strategy version at any time while an earlier version is running:

- **While the new version is still being written or proposed,** the **Strategy** screen shows the **Proposed** version side by side with the **Approved** version so you can compare every section line by line. Your running campaign keeps using the approved version until you press **Approve version N**.
- **When you approve the new version:**
  - The old version is marked **Superseded** in **Version history** (where you can still click **View** to read it, or **Edit** to base a future version on it).
  - **Sequences you already approved finish as they were approved.** Every lead whose email sequence you already approved keeps the exact emails and follow-up days you approved; nothing rewrites or cancels their remaining steps.
  - **New leads use the new version.** Leads found and enrolled after approval follow the new version's places, categories, listing pages, fit criteria, angles, steps, and daily volume.
  - **Changed angles or steps return a trusted campaign to reviewing every sequence.** Once a campaign has had 20 sequences in a row approved without edits, it can earn **Trusted** status and send sequences that pass all code and fact checks (showing 1 in 10 as a spot check). If your newly approved strategy changes any opening angle or changes any step's day or wording, the campaign automatically goes back to **Review all** so you approve every sequence yourself until the new wording earns trust again. If the angles and steps stayed identical (for instance, you only added a city or changed **Daily volume**), its trust level is kept.

## 7. Read a lead's evidence and follow its links

To see why the agent picked a business and check the facts behind its draft, open **Leads** in the agent's left-hand menu and click the business's name.

On the right-hand side of the lead's page:

- **Why it qualified** shows the lead's score (`out of 100`) and a short explanation of how it matched (or missed) your brief.
- **Evidence from their site** (for strategies using **Quotes from the lead's own site**) shows up to 5 exact quotations gathered from that business's website:
  - Each quote has a label naming what it bears on: **What they do**, **Who they serve**, or **Visible need**.
  - Beside that label is a link to the page where the quote appeared, such as `clinic.example.com/services` or `clinic.example.com/about`. Click the link to open that page in a new browser tab and read the quote on the live site yourself.
  - Beneath the quotes, Outreach notes the domain and date they were read. Every quote is checked word for word against the page text before it is saved; anything the model paraphrased or invented is thrown away, so drafts built on those quotes never cite something the business did not actually write on its site.
- **Site check** (for strategies using **Website check**) lists concrete faults seen on the website, such as **No HTTPS**, **Not usable on a phone**, **Slow**, **Broken images or files**, **Out-of-date year**, or **Old platform**.
- **How to reach them** lists the email address collected, marked **published on their site**, and **Everything that happened** on the left shows the full timeline of when the lead was found, checked, scored, drafted, approved, and contacted.
