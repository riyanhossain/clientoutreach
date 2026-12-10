# R8 web app design

The approved look for R8 ([architecture-web.md](../../docs/architecture-web.md) §10), approved by the owner on 2026-12-10. Open `index.html` in a browser.

- **Style:** tasteskill app style "Framed sheet" (seed 668318034). A teal-grey frame (`#f3f7f7`) holds the sidebar and top bar, and the work sits on a white sheet. Teal `#1b6c80` marks only the main data element of each screen.
- **Typeface:** IBM Plex Sans for now. The owner will revisit it, so the face is one token.
- **Signature element:** the sequence strip (`strip()` in `data.js`), and the product mark drawn from it.
- **Mocked screens:** Overview (`fleet.html`), Approvals, a lead, the first run, and Sign in. Every other screen follows the same shell and tokens, with its content from the old design in `design/out/` until CO-170 removes it.

These are static mockups with sample data from `data.js`, whose totals are checked by `console.assert`. The fonts load from Google Fonts here only; the app self-hosts them (CO-152).
