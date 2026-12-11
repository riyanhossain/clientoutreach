# Dashboard design

The approved design is the R8 web app's, in [`design/web/`](web/README.md): open `design/web/index.html` to reach every screen. The app's tokens in `web/src/styles/tokens.css` take their values from `design/web/outreach.css`.

The old dashboard's mockups (`design/out/`, built by `build.mjs` from `styles.css`) were removed with the old screens in CO-170. They are in git history before that change.

## Rules for implementers

- **Where a task's Acceptance and the design differ, Acceptance wins.** Say so in the PR; don't silently drop either.
- **Words on screen come from the design.** Labels are written for the owner ("Hunt for new leads", "What the bot found"), not for the system ("source.osm.fetch", "findings").
- **A percentage is shown only when its denominator is at least 20;** below that, show the two counts and "too few to say".
- **The fonts are bundled.** The mockups load fonts from Google Fonts for convenience; the product loads nothing from the network.
- **Dark mode** follows the system setting.

## Sample data

Everything in the mockups is invented: every name, business, `.example` address, model id, count, time and cost.
