# R11: a new look

These files are the proposed R11 look of the web app ([architecture-r11.md](../../docs/architecture-r11.md)). The owner asked on 2026-12-25 for dashboard inspiration from FoxReach's app. Only the traits were taken: the layout, the warm ground, the grouped sidebar, the metric cards, the panels and the timeline. The words, the data, the wordmark, the orange and every screen's content are our own. Open `index.html` to reach every screen.

- **Style:** "Warm sheet". A warm off-white ground holds one white sheet with a thin border. The sheet holds the sidebar, the top bar and the page.
- **Colour:** one burnt orange (`--primary` `#c4501c` as a fill, `--accent` `#b84a17` as text and lines) marks the primary button, the current navigation item's icon, count badges, the active tab, step numbers, meters and the drafted answer. Everything else is warm neutral. Status pills are pale tints. Green numbers mean good news.
- **Typeface:** IBM Plex Sans, as in R8. It is one token (`--font`).
- **Dark:** its own warm near-black set (`#0f0e0d` ground, `#1a1917` sheet), with the orange lifted to `#ef8a57` for text. It is not the light set inverted.
- **Static mockups with sample data.** Every name, business, `.example` and `example.com` address, count, time and cost is invented. Each field shown exists in an API answer today. Two screens read a route they do not call now: the overview's campaigns summary reads the campaigns list, and the inbox's thread and lead pane read the lead's page.
- **Fonts:** the mockups load IBM Plex Sans from Google Fonts. The app keeps its bundled copy and asks Google for nothing.
- **Phone:** below 861 px the sidebar opens as a drawer from the menu button (`overview.html#nav`). The inbox shows one pane at a time (`inbox.html#thread`, `inbox.html#lead`), and so does Approvals (`approvals.html#item`).

| File | What it is |
|---|---|
| `index.html` | The list of screens |
| `overview.html` | One agent's overview: metric cards, Needs you, campaigns, pipeline, sequences in flight |
| `inbox.html` | Alerts above three panes: the replies, the thread with the drafted answer, the lead |
| `campaign.html` | A campaign: tabs with counts, the sequence as a numbered timeline with the threaded steps, replies by step |
| `channels.html` | Email's health today: caps, bounces, stop requests, the last send |
| `connections.html` | Each mailbox's health, domain authentication, the ramp, the mail server, the model |
| `leads.html` | Leads: summary cards, filters, stage pills, Download |
| `approvals.html` | The queue and one new sequence |
| `signin.html` | Sign in |
| `r11.css` | The mockups' one stylesheet; its tokens are `tokens.css`'s values |
| `tokens.css` | The replacement for `web/src/styles/tokens.css`, copied in by CO-213 |
| `screenshots/` | Each screen at 1440 px light and dark and at 390 px; `-thread`, `-lead`, `-item` and `-nav` are the phone's other panes and the drawer |
