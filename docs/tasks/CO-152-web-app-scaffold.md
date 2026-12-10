---
id: CO-152
title: The web app scaffold: React, Tailwind, the shell and sign-in screens
milestone: R8
wave: 48
priority: P0
size: L
area: webapp
difficulty: D3
profile: claude-high
reviewers: []
depends_on: [CO-172]
owns: [web/**, design/web/**, Dockerfile, .dockerignore, Makefile, .github/workflows/**, .gitignore]
---

## Context
R8 replaces the `html/template` screens with a single-page app built into the Go binary ([architecture-web.md](../architecture-web.md) §10, decision 1). This task lays the ground every slice builds on: the project, the look, the shell, the router, the API client, shared components, and the Sign-in and Setup screens. The approved mockups are in `design/web/` (open `design/web/index.html`); the tokens are in `design/web/outreach.css`.

## Target
`web/` at the repository root, its `go:embed`, and the build in Docker, the Makefile and CI.

## Change
0. **Commit the approved mockups first.** Copy these files, unchanged, from `/Users/mehrabriyan/orca/projects/clientoutreach/.taste-skill/mockups/` (a git-ignored folder on this machine) into `design/web/`: `index.html`, `fleet.html`, `approvals.html`, `lead.html`, `welcome.html`, `signin.html`, `app.css`, `outreach.css`, `data.js`, `charts.js`. Do not copy `fonts.html`. Add `design/web/README.md` saying: the approved R8 look (architecture-web.md §10), approved on 2026-12-10, tasteskill style "Framed sheet", seed 668318034; teal `#1b6c80` only on the main data element; IBM Plex Sans for now (one token, the owner will revisit it); the sequence strip is the signature element; static mockups with sample data whose totals `data.js` checks with `console.assert`; the app self-hosts its fonts. If that folder is missing, `ask` the coordinator.
1. **The project.** Vite, React 19, TypeScript in strict mode, Tailwind CSS v4 (`@tailwindcss/vite`), shadcn/ui components copied into `web/src/components/ui/` (only those the shell and the two screens use), TanStack Query, React Router, `lucide-react`, and `@fontsource/ibm-plex-sans` (400, 500, 600). Dev: Vitest, Testing Library, jsdom. Exact versions and `package-lock.json` committed. Each dependency free and open source, listed in the PR.
2. **Tokens** in `web/src/styles/tokens.css`, mapped into Tailwind's `@theme`: the light values from `design/web/outreach.css`, and a dark set (true-neutral `#000`/`#111` grounds, the teal lifted to at least 3:1 on `#111`), chosen by `prefers-color-scheme`. The typeface is one variable, `--font`, so it can change later (decision 3). Self-hosted fonts only: no request to Google Fonts.
3. **The shell** (§10.2), as in the mockups: `AppShell` (the tinted frame, a 228 px sidebar, a 48 px top bar, the white sheet inset 8 px with radius 16), `Sidebar` (the product mark from `design/web/data.js`'s `MARK`, the agent switcher with "All agents" and one entry per agent from `GET /api/agents` once it exists, else just "All agents", and the navigation from `web/src/nav.ts`), `TopBar` (the search box, shown only in one agent's scope, and the account menu with Sign out), and the phone fold below 860 px.
4. **The router** in `web/src/routes.tsx`, a list each slice appends to; and `web/src/nav.ts`, the sidebar's entries by scope, the same. Unknown paths show a plain "Not found" in the shell.
5. **The API client** `web/src/api/client.ts`: `api<T>(path, init?)` sends and reads JSON with same-origin credentials, throws `ApiError {status, code, fields}`, and on 401 goes to `/setup` when the answer says `setup_needed`, else to `/sign-in`. One `QueryClient`: refetch on window focus, `staleTime` 10 s.
6. **Sign-in and Setup** (`web/src/routes/sign-in/`, `web/src/routes/setup/`), as in `design/web/signin.html`, on CO-151's routes: `POST /api/auth/sign-in`, `POST /api/auth/setup` with the `code` from the link, `GET /api/auth/me`. Setup asks for email and password twice. Field errors show beside their field.
7. **Shared components** in `web/src/components/`: `Panel`, `Kpis` (one container split by rules, a lead figure), `Pill`, `Meter` (a track at the true ratio), `SequenceStrip` (sent, planned, reply, cancelled, today; ported from `strip()` in `design/web/data.js`), `BarsChart` (ported from `bars` in `design/web/charts.js`: one highlighted bar, a dashed reference line, annotations), `Empty`; and `web/src/lib/format.ts` (money with 2 decimals, counts with separators, signed changes with a true minus, relative times).
8. **Embedding.** `web/embed.go`, package `webui`: `//go:embed all:dist` and `var Dist embed.FS`. `web/dist/` is git-ignored except a committed `web/dist/.gitkeep`, so `go build ./...` works without Node.
9. **Build.** The Dockerfile gains a `node:22` stage running `npm ci && npm run build` whose `dist` is copied in before `go build`. The Makefile gains `web` (that build), `build` depends on it, and `web-check` (`npm ci`, `npm run typecheck`, `npm test -- --run`, `npm run build`). CI (as split by CO-172) gains a `web` job running `make web-check` with Node 22 and the npm cache, in parallel with the others and required by `verify`; `web/**` counts as code for CO-172's docs-only skip. The Vite dev server proxies `/api` to `http://127.0.0.1:7878`.

## Interfaces
- **Consumes:** CO-151's `/api/auth/*` routes and their JSON (as written in CO-151 step 9).
- **Produces:** `webui.Dist`; `web/src/routes.tsx`, `web/src/nav.ts` (shared, append-only); `api`, `ApiError`, the shared components and formatters above. CO-153 serves `webui.Dist`.

## Constraints
- Names come from [architecture-web.md](../architecture-web.md), then architecture-fleet.md and architecture.md. If a name you need is missing, `ask`.
- Never contact a real person or a live account. Tests use the existing in-process fakes.
- Secrets are write-only (R8-5): no response, log line or error carries a stored key, password, token or code.
- Keep it simple: nothing the Acceptance doesn't need. Run only the tests for the packages you changed (and `npm run typecheck && npm test` in `web/` if you touched it); CI runs `make verify`.
- TypeScript strict, no `any` without a one-line reason. No chart library: charts are small SVG components to the design's rules.
- The design's rules hold: no gradients, no shadows at rest, colour only on data and status, one near-black primary button per screen, tabular figures on numbers.

## Ownership
May edit the paths in `owns`. Ask before touching anything else.

## Acceptance
- [ ] `npm run typecheck` and `npm test` pass in `web/`; Vitest covers `format.ts`, `SequenceStrip`'s marks and the client's 401 routing.
- [ ] `go build ./...` passes with only `web/dist/.gitkeep` present.
- [ ] `docker build .` succeeds and the image serves the built app.
- [ ] Screenshots of Sign in, Setup and the empty shell at 1440 px (light and dark) and 390 px, next to `design/web/signin.html`.
- [ ] `make verify` is green in CI with Node installed.

## References
architecture-web.md §10 · design/web/
