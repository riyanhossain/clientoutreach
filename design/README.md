# Dashboard design

The approved design is R11's "Warm sheet", in [`design/web-r11/`](web-r11/README.md) (owner decision 2026-12-25, [architecture-r11.md](../docs/architecture-r11.md)): open `design/web-r11/index.html` to reach every screen. The app's `web/src/styles/tokens.css` is a copy of `design/web-r11/tokens.css`.

R8's "Framed sheet" in [`design/web/`](web/README.md) is history: it stays in git and no longer decides how a screen looks.

The old dashboard's mockups (`design/out/`, built by `build.mjs` from `styles.css`) were removed with the old screens in CO-170. They are in git history before that change.

## Rules for implementers

- **Where a task's Acceptance and the design differ, Acceptance wins.** Say so in the PR; don't silently drop either.
- **Words on screen come from the design.** Labels are written for the owner ("Hunt for new leads", "What the bot found"), not for the system ("source.osm.fetch", "findings").
- **A percentage is shown only when its denominator is at least 20;** below that, show the two counts and "too few to say".
- **The fonts are bundled.** The mockups load fonts from Google Fonts for convenience; the product loads nothing from the network.
- **Dark mode** follows the system setting.

## Sample data

Everything in the mockups is invented: every name, business, `.example` address, model id, count, time and cost.
