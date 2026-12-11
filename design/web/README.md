# The R8 web app: the approved look

These files are the approved look of the R8 web app ([architecture-web.md](../../docs/architecture-web.md) §10), approved by the owner on 2026-12-10. Open `index.html` to reach every screen.

- **Style:** tasteskill app style "Framed sheet", seed 668318034. A tinted frame holds the sidebar and the top bar; each page sits on a white sheet.
- **Colour:** the teal `#1b6c80` marks only the main data element of each screen, and the product mark. Everything else is neutral; status pills are pale tints.
- **Typeface:** IBM Plex Sans, for now. It is one token (`--font`), and the owner will revisit it.
- **Signature element:** the sequence strip (sent, planned, reply, cancelled, today), and the product mark drawn from it.
- **Static mockups with sample data.** Every total on screen is computed from the rows in `data.js`, which checks them with `console.assert`. Open the browser console to see a total that no longer adds up.
- **Fonts:** the mockups load IBM Plex from Google Fonts. The app self-hosts its fonts and never asks Google for them.

| File | What it is |
|---|---|
| `index.html` | The list of screens |
| `fleet.html` | Overview, every agent at a glance |
| `approvals.html` | Approvals, one agent's queue |
| `lead.html` | A lead: the conversation, the sequence and the evidence |
| `welcome.html` | First run, setting up the first agent |
| `signin.html` | Sign in |
| `app.css` | The neutral app foundation the style is built on |
| `outreach.css` | This style's tokens and screens; the app's `web/src/styles/tokens.css` takes its values from here |
| `data.js` | The sample data, the icons, the mark (`MARK`) and the sequence strip (`strip()`) |
| `charts.js` | The small SVG charts; `bars` is the reference for the app's `BarsChart` |
