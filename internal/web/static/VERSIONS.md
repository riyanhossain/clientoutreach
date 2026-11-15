# Vendored files

Everything a dashboard page loads is in this directory and embedded in the binary, so no page load leaves the machine. Replace a file only with an official release, and update this table.

| File | Project | Version | Source | License | SHA-256 |
|---|---|---|---|---|---|
| `htmx.min.js` | htmx | 2.0.11 | https://github.com/bigskysoftware/htmx/releases/download/v2.0.11/htmx.min.js | BSD Zero Clause | `d6fdc75f204e6bdefa99b69bf1e6d4ac69b8a364f77929f45c13476b4000f717` |
| `Geist.woff2` | Geist (variable, weights 100–900) | 1.9.2 | `geist-font/Geist/webfonts/Geist[wght].woff2` in https://github.com/vercel/geist-font/releases/download/v1.9.2/geist-font-v1.9.2.zip | SIL Open Font License 1.1, see `OFL.txt` | `3626eba547294501c8a4d662c7d9ea3b49734409a4c5a1ccf12fa86429b1687e` |
| `GeistMono.woff2` | Geist Mono (variable, weights 100–900) | 1.9.2 | `geist-font/GeistMono/webfonts/GeistMono[wght].woff2` in the same archive | SIL Open Font License 1.1, see `OFL.txt` | `5d93ee62680bbec1abc5405c2658311f9396f6f9a821ef8551ec463887e600d4` |
| `OFL.txt` | Geist license | 1.9.2 | `geist-font/OFL.txt` in the same archive | — | `021caa749f89fecd7c2e40a50499de29e84d2bc19251659b47d499c2fbfffc17` |

`app.css` is not vendored: it starts from `design/styles.css`, with the dark tokens moved under `prefers-color-scheme: dark` and the Geist faces declared from the files above.
