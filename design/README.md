# Dashboard design

The approved look of the Outreach dashboard. Build the screens to match these files.

- **Figma:** https://www.figma.com/design/9tp1jfeKsQY41C5uaG44DC (page "Screens", 19 frames at 1440 px, the fleet, first-run and connections screens in the top row; variable collection "Outreach tokens" with Light and Dark modes; eight Geist text styles). The R3 screens (CO-053: Connections' sending pool, Approvals' spot check, Campaign trust), R4 screens (CO-072: Brief, Strategy, Strategy edit, Lead evidence, Fleet strategy states), R5 screens (CO-093: Posts, Publishing on Connections, Social networks and unresolved posts on Channels, Posts waiting on Approvals, Fleet Publishing, Fleet posts), R6 screens (CO-113: Environments, One environment, Remote browser view, Social approvals, LinkedIn browser channel, LinkedIn person signals, Fleet and Bot browser resources and turns) and R7 screens (CO-131: Campaigns compared, Experiments, Draft quality, Suggestions) are in the HTML and not yet re-imported into Figma.
- **HTML:** `design/out/<screen>.html`, one self-contained file per screen. Open any of them in a browser.
- **Tokens and components:** `design/styles.css`. Start the product's stylesheet from this file.

The Figma frames were generated from the HTML, so the HTML is the source. To change the design, edit `build.mjs` or `styles.css`, run `node design/build.mjs`, and re-import the changed screen into Figma.

## The style

"Achromatic ledger", dealt by the taste skill (seed 2039850130) and kept whole:

- **No colour in the chrome.** Sidebar, buttons and tabs are ink and grey. The one primary button per screen is near-black.
- **One hue, on the data.** Ledger-ink blue (`--data`, `#1d5fbf`) marks the main data element of each screen: the pipeline bars, the spend bars, the sends during ramp-up, the uptime spans, a reply.
- **Status colour only on status:** green for working, red for stop and do-not-contact, amber for something waiting on the owner.
- **A blue-grey ground** (`--ground`, `#f2f4f7`) with white cards, a 1px border and no shadow.
- **Geist** at 400, 500 and 700. Bold is for money only. Tabular figures everywhere.
- **Sizes:** title 24, lead figure 30, figure 24, section 16, body 14, small 12.

## The product's own element: the sequence strip

A line for ten days with one mark per email step: a filled dot for sent, a hollow dot for planned, a blue diamond for a reply, a cross for cancelled. It appears on Overview (sequences in flight), Approvals (planned days), Lead detail and Campaign setup. Draw it as inline SVG from the lead's messages; `strip()` in `build.mjs` is the reference.

## Screens

| File | Route (architecture §8) | Built by |
|---|---|---|
| `overview.html`, `overview-dark.html` | `GET /` | CO-022 |
| `approvals.html` | `GET /approvals` | CO-023, the spot check in the queue by CO-062, waiting posts card by CO-103 |
| `approvals-spot-check.html` | `GET /approvals`, a spot check selected (architecture-fleet §13.3) | CO-062 |
| `approvals-social.html` | `GET /approvals`, social items selected (architecture-fleet §16.7, §16.9) | CO-127 |
| `posts.html` | `GET /posts` (architecture-fleet §15) | CO-103 |
| `inbox.html` | `GET /inbox` | CO-023 |
| `leads.html` | `GET /leads` | CO-022 |
| `lead.html` | `GET /leads/{id}` | CO-022, evidence quotes by CO-080, LinkedIn person signals by CO-127 |
| `brief.html` | `GET /brief` (architecture-fleet §14.4) | CO-080 |
| `strategy.html` | `GET /strategy` (architecture-fleet §14.4) | CO-080 |
| `strategy-edit.html` | `GET /strategy/{id}?edit=1`, editing a version (architecture-fleet §14.4) | CO-080 |
| `campaigns.html` | `GET /campaigns` (architecture-fleet §17.2, §17.5) | CO-135 |
| `campaign.html` | `GET /campaigns/{id}`, trust at review all | CO-024, the trust panel by CO-062 |
| `campaign-trusted.html` | `GET /campaigns/{id}`, a trusted campaign | CO-062 |
| `experiments.html` | `GET /experiments` (architecture-fleet §17.5, §17.6) | CO-139 |
| `quality.html` | `GET /quality` (architecture-fleet §17.2, §17.5) | CO-136 |
| `suggestions.html` | `GET /suggestions` (architecture-fleet §17.5, §17.6) | CO-142 |
| `channels.html` | `GET /channels` | CO-024, social networks and unresolved posts by CO-103, LinkedIn browser channel by CO-127 |
| `costs.html` | `GET /costs` | CO-008 |
| `system.html` | `GET /system` | CO-008 |
| `settings.html`, `settings-profile.html`, `settings-countries.html` | `GET /settings…` | CO-009 |
| `foundations.html` | none (colour, type, controls) | reference only |
| `fleet.html` | `GET /` on the fleet service (architecture-fleet §11, §14.4, §15, §16) | CO-037, strategy states by CO-081, posts by CO-105, browser environments and social work by CO-125 |
| `environments.html` | `GET /environments` on the fleet service (architecture-fleet §16.9) | CO-125 |
| `environment.html` | `GET /environments/{slot}` on the fleet service (architecture-fleet §16.9) | CO-125 |
| `environment-view.html` | `GET /environments/{slot}/view` on the fleet service (architecture-fleet §16.6, §16.9) | CO-128 |
| `fleet-publishing.html` | `GET /publishing` on the fleet service (architecture-fleet §15.6) | CO-104 |
| `fleet-bot.html` | `GET /bots/{slot}` on the fleet service | CO-037, browser choice and shared resources by CO-125 |
| `fleet-new-bot.html` | `GET /bots/new` on the fleet service | CO-037, starting points by CO-041 |
| `fleet-welcome.html` | `GET /welcome` on the fleet service: the first run | CO-041, planning model and strategy landing by CO-081 |
| `connections.html` | `GET /settings/connections` in a bot: mailboxes, the mail server, domain checks and publishing | CO-040, the sending pool by CO-061, publishing by CO-098 |

The page frame (sidebar, product mark, title row) is the same in every file and is built by CO-008.

## Rules for implementers

- **Where a task's Acceptance and the design differ, Acceptance wins.** Say so in the PR; don't silently drop either.
- **Words on screen come from the design.** Labels are written for the owner ("Hunt for new leads", "What the bot found"), not for the system ("source.osm.fetch", "findings").
- **A percentage is shown only when its denominator is at least 20;** below that, show the two counts and "too few to say" (see the pipeline card).
- **The fonts must be bundled.** The HTML loads Geist from Google Fonts for convenience; the product may load nothing from the network, so vendor the Geist files (SIL Open Font License) into the binary.
- **Dark mode** follows the system setting and uses the dark token set at the top of `styles.css`.
- **Phone layouts are not part of the product yet** (the dashboard is reachable only from the owner's Mac). The stylesheet still folds cleanly at tablet and phone width; keep those rules.

## Sample data to replace

Everything in the mockups is invented: the owner "Sam Rivera, Northlane Studio", every business name and `.example` address, the model ids, and all counts, times and costs. The figures are computed in `build.mjs` and checked against each other there, so the screens agree with themselves.

## Checks that were run

Each screen was measured in a real browser at 1440, 768 and 390 px with the taste skill's inspector: no failures. Two warnings are accepted on purpose: on Approvals and Inbox the list is shorter than the detail beside it, which is how a list-and-detail screen works.
