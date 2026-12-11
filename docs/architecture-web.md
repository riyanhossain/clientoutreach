# R8 — The web app

Date: 2026-12-10
Status: **Approved by the owner on 2026-12-10.** Tasks CO-151 to CO-171.

This document changes [architecture-fleet.md](./architecture-fleet.md) and [PRD-v2.md](./PRD-v2.md) for release R8. Where they differ, this one wins. Anything they say that is not changed here still holds: the safety guard, the shared do-not-contact lists, the country rules, the caps, the sending pool, strategies, publishing, browser channels and the improvement tools.

## 1. Intent

The owner wants Outreach to be **a web app they can run on their own computer or on any server**, including the VPS they already rent, and reach from a browser. The screens are rebuilt in **React and Tailwind** with a professional look. The Go backend and everything it does stay.

They also want **no limit on how many bots they run**, each with its own unique ID instead of a slot number from 1 to 5, and the bots renamed **agents**.

## 2. Decisions made by the owner (2026-12-10)

1. **Stack.** The backend stays Go. The screens become a single-page app: Vite, React, TypeScript, Tailwind CSS and shadcn/ui. The built files are embedded in the Go binary with `go:embed`. Go answers a JSON API. Next.js was considered and rejected (§4).
2. **Where it runs.** On the owner's computer or on any Linux server. A server install has a sign-in and HTTPS.
3. **The look.** The approved mockups, in the tasteskill app style "Framed sheet" (seed 668318034), are the design (§10.3). The typeface stays IBM Plex Sans for now. The owner will revisit fonts later, so the face is one token.
4. **"Bots" become "agents"** in the screens, the API and the docs.
5. **No cap on agents.** Each agent has a unique ID (§6.1).
6. **One service runs every agent.** Each agent keeps its own database, secrets and budget, but they run in one process and one container. There is no longer a container per agent (§4).
7. **Routing.** Small or easy tasks (D1, D2) go to GitHub Copilot. Everything else (D3, D4) goes to Claude (§15).
8. **Start fresh.** No install holds data that must be kept, so every R8 install starts empty. Version 1's standalone mode, the v1-to-fleet upgrade, and version 2's per-bot volumes are dropped (§12).
9. **Sign in everywhere,** on the owner's computer as on a server: one gate (§7).

## 3. Goals, non-goals, anti-goals

**Goals**
- The same product, reached from a browser, from the owner's machine or a server.
- Any number of agents, each with a stable unique ID, created and deleted from the screens.
- One sign-in for one owner account; HTTPS on a server without the owner handling certificates.
- The approved look on every screen, on desktop, tablet and phone.

**Non-goals**
- More than one user account, roles, teams or sign-up. One owner, as before.
- A hosted service run by anyone else. Each owner runs their own copy.
- New outreach features. R8 changes how the product is reached and run, not what it does.
- A desktop app.

**Anti-goals**
- Weakening any guardrail (architecture-fleet §10) to make the move easier.
- An API that ever returns a stored secret. Secrets stay write-only.
- A second backend in Node. Node is only a build tool.

## 4. Approaches considered

**Screens**

| Approach | Trade-off | Verdict |
|---|---|---|
| Vite SPA embedded in the Go binary | One program and one container per install. Node is needed only while building. | **Chosen** |
| Next.js as its own server | A second runtime beside Go, and sign-in checks in two places. Server rendering gives a private dashboard nothing. | Rejected |
| Keep `html/template` and restyle it with Tailwind | Cheapest, but not what the owner asked for. | Rejected |

**Running agents**

| Approach | Trade-off | Verdict |
|---|---|---|
| One service runs every agent in-process | No Docker permissions needed to add an agent. About 50 MB in total instead of about 50 MB per agent. One thing to host. Agents share one process, so the isolation between them is structural (§13) instead of a container boundary. | **Chosen** |
| A container per agent, created on demand | Strongest separation. But the app needs Docker's create permission, which on a server amounts to full control of the machine if the app is broken into, and the memory cost grows per agent. | Rejected |

**Sign-in**

| Approach | Trade-off | Verdict |
|---|---|---|
| Always sign in, on a computer and on a server | One code path and one gate. The first run creates the owner account. | **Chosen** |
| The key link on a computer, a sign-in on a server | Two gates to keep correct. | Rejected |

## 5. What runs after R8

| Container | Role | Change |
|---|---|---|
| `outreach` | The one service: the JSON API, the embedded web app, the agent registry and shared lists (today's `fleet.Store`), and every agent in-process | Replaces `fleet` and `bot-1` … `bot-5` |
| `docker-proxy` | Starts and stops the browser and publishing containers, and reads their resource use | Unchanged, but it no longer touches agents |
| `browser-1` … `browser-5` | One headless Chromium per browser environment | Unchanged: environments keep their own 1–5 slots, independent of agents (§6.6) |
| `postiz` and its services | Social publishing | Unchanged |
| `caddy` | HTTPS for a server install, under the Compose profile `server` | New (§8) |

On a computer, `outreach` publishes `127.0.0.1:7878` only, as today. On a server, it publishes nothing: Caddy publishes 80 and 443 and passes requests to `outreach:7878` on an internal network.

**Data layout** in the `outreach-data` volume:

```
/data/outreach.db               the registry and shared lists (today's fleet database)
/data/auth.db                   the owner account and sessions (§7)
/data/agents/<id>/outreach.db   one agent's database
/data/agents/<id>/secrets/      one agent's secrets store
```

There are no automatic backups today, and R8 adds none.

## 6. Agents

### 6.1 Identity

- **ID:** `ag_` followed by 12 random lowercase base32 characters from `crypto/rand`, for example `ag_7k2m4x4qpz3c`. It is created once, never reused and never changes. URLs and the API use it.
- **Name:** the owner's label, for example "Web clients, Austin". It can be edited and need not be unique.
- **No cap.** The registry has no slot column and no `BETWEEN 1 AND 5` check. The only practical limit is the machine; the Resources screen shows memory and CPU for the whole service (§10.4).

### 6.2 The registry

The fleet database gains a migration that replaces every `slot` and `holder_slot` column with `agent_id TEXT` (`bots`, `server_claims`, `leases`, the browser link `env_slot`, events). Exported names in `internal/fleet` move from `Slot int` to `AgentID string`, and `Bot` becomes `Agent`. No install has data that must be carried over (decision 8), so the migration rebuilds the tables empty.

- **Agents are listed oldest first,** by `created_at` and then by insertion order (`rowid`). The random ID never decides the order.
- **Event kinds for agents** are `agent.created`, `agent.paused`, `agent.resumed` and `agent.deleted`. They replace `bot.created`, `bot.updated`, `bot.started`, `bot.stopped` and `bot.archived` (architecture-fleet §5). The other kinds keep their names.

### 6.3 The host

A new package, `internal/host`, owns the running agents:

```go
func New(cfg Config, reg *fleet.Store, deps Deps, clk clock.Clock) *Host
func (h *Host) Start(ctx context.Context, id string) error   // builds and runs one agent: app.Build with its own data dir, its jobs, its schedules
func (h *Host) Stop(ctx context.Context, id string) error    // drains its jobs and closes its database
func (h *Host) Agent(id string) (*app.App, bool)            // the running instance, for the API
func (h *Host) Run(ctx context.Context) error                // starts every agent marked running, stops all on shutdown
```

- `Deps` holds what every agent's instance shares: the `fleetclient.LocalDeps` each agent's in-process registry client calls, and a per-agent `app.Options` function (tests use it to hand in fakes).
- `app.Build` refuses a `config.Config` without a registry, so every agent's `safety.Guard` asks the registry in the product. `safety.WithFleet` stays optional only for package unit tests.
- `app.Build` takes everything from its `config.Config`: the data dir, the agent ID, and the in-process registry client (below). It reads nothing from the environment. Today `wire.go` reads `OUTREACH_BOT_SLOT`, `OUTREACH_FLEET_URL`, `OUTREACH_FLEET_TOKEN` and `OUTREACH_OWNER_KEY` directly. Those reads are removed.
- **The registry client is in-process.** The agent-side `fleetclient` interface stays the contract that safety, browser channels, posts and the summary already use. Its HTTP implementation is replaced by an adapter that calls `fleet.Store` directly, **bound to one agent ID at construction**, so an agent can only ever act as itself (invariant R8-2).
- Each agent's log lines carry `agent=<id>` (a `slog` attribute on the instance's logger).
- The summary poller, the cookie-swap proxy, ports 7801–7805, `IsBotAddr`, per-bot tokens, per-bot owner keys and the bot-to-fleet HTTP API (`internal/fleet/api`) are deleted, since they exist only because agents were containers.
- **Lifecycle:**
  - **Create** writes the agent's registry row, creates its data dir and starts it.
  - **Pause** means what it means today: the agent keeps running, its screens work, and it still reads replies and opt-outs, but it drafts and sends nothing new until resumed. `Host.Stop` is not used for pausing.
  - **Delete** stops the agent and removes its data dir after the owner confirms by typing its name. Its entries in the shared do-not-contact lists stay, since shared lists only grow (invariant 10). Its holds in the shared contact register stay too and lapse by their own rules, so a person who replied to a deleted agent is not cold-emailed by another agent.
- `Host.Stop` is used for delete and for shutdown.

### 6.4 Memory and limits

One process replaces six. The Compose memory limit for `outreach` is raised from 256 MB per bot to a single limit the install can change, defaulting to 1 GB. Per-agent CPU and memory charts go away, since Docker measures containers. The Resources screen shows the service's total and each browser container, and per agent it shows what is per agent: model spend, tokens and jobs run.

### 6.5 Per-agent publishing

Unchanged in substance: one Postiz workspace and key per agent, stored in that agent's own secrets. Postiz's networks no longer list `bot-N-net`; it joins the one internal network with `outreach`.

### 6.6 Browser environments

Unchanged: five environment slots, `browser-1` … `browser-5`, each linked to any number of agents. A lease's holder becomes an agent ID instead of a bot slot. The cap of five environments is not part of this change.

### 6.7 Packages

| Package | Owns |
|---|---|
| `internal/host` | The running agents (§6.3) |
| `internal/auth` | The owner account, sessions, the setup code, sign-in throttling, `reset-password`, and `auth.Gate` (§7). Its tables (`owner`, `setup`, `sessions`, `sign_in_failures`) live in their own database, `/data/auth.db`, so its migrations never wait on the registry's. |
| `internal/api` | Every JSON handler, one file per area (`internal/api/<area>.go`), and `api.New(deps) http.Handler`, which mounts `/api/*`, the embedded app and `auth.Gate` |
| `web/` (Go package `webui`) | The React app and its `go:embed` |
| `internal/web` | Removed in wave 52. Until then its handlers are the reference the slices port from; from wave 48 it is no longer mounted. |
| `internal/fleet/web`, `internal/fleet/api`, the HTTP side of `internal/fleetclient` | Removed in wave 48 (§15) |

## 7. Sign-in

- **One owner account,** with an email (used as the username, never sent anything) and a password.
- **First run.** The service makes a one-time setup link, `<address>/setup?code=<32 random bytes>`, while no owner account exists (§8 says where it appears). Only that link can create the owner account, so a stranger who finds a fresh server first cannot claim it. The code is single-use and is cleared when the account exists.
- **Passwords:** at least 12 characters. Stored as PBKDF2-HMAC-SHA256 with 600,000 iterations and a 16-byte salt, using the standard library's `crypto/pbkdf2` (Go 1.24 and later), so no new dependency.
- **Sessions:** a random 32-byte token in a cookie `outreach_session`: `HttpOnly`, `SameSite=Lax`, `Secure` on HTTPS, `Path=/`, 30 days. Only its SHA-256 is stored. Signing out deletes it. Changing the password ends every other session.
- **Throttling:** after 5 failed sign-ins from one address in 15 minutes, that address waits 15 minutes. The response never says whether the email or the password was wrong.
- **Forgotten password:** `outreach reset-password`, run on the server (`docker compose exec outreach outreach reset-password`), sets a new one and ends every session. There is no reset email.
- **One gate** (invariant 14 rewritten as R8-3): every route except `/api/auth/*`, `/setup` and the static files of the app passes through one middleware, `auth.Gate`, which checks the session. It replaces `web.Gate` and the owner key. Changes keep the same-origin rule. Pages are never framed.
- The owner key, the `?key=` link and the `outreach_owner` cookie are removed.

## 8. HTTPS on a server

The service never handles certificates itself. Something in front of it does, and two setups are supported:

- **A plain server:** `sh install.sh --domain <name>` writes `OUTREACH_PUBLIC_URL=https://<name>` to `.env` and starts the Compose profile `server`. Caddy gets and renews a Let's Encrypt certificate itself and passes everything to `outreach:7878`. The domain's DNS must point at the server first; the guide says how, in plain words.
- **A server that already runs a reverse proxy,** such as Dokploy with Traefik. This is the owner's own VPS, where Traefik already holds 80 and 443. The stack is deployed as a Compose app, without the `server` profile. The proxy routes the domain to `outreach:7878` and issues the certificate. `OUTREACH_PUBLIC_URL` is set in the app's environment. The guide has a section for Dokploy.

In both setups:
- **`OUTREACH_PUBLIC_URL`** is the one origin the same-origin check accepts. Its scheme decides the session cookie's `Secure` flag. Unset, the service is on a computer: `http://127.0.0.1:7878`.
- **The client address** for sign-in throttling is the proxy's `X-Forwarded-For` hop, taken only when the request comes from the proxy's private network. Otherwise it is the connection's address.
- **The setup code** (§7) is made by the service on its first start while no owner account exists. It writes the setup link to its log and prints it again on `outreach setup-link`. `install.sh` runs that command, and on Dokploy the link is in the app's logs.
- **Postiz** needs its own host name for its cookies, as on a computer (R5-7). Use a one-level subdomain such as `<name>-postiz.<domain>`, so a Cloudflare certificate for `*.<domain>` covers it. The proxy sends the Postiz domain to `outreach:7809`, as on a computer. That listener lets a request through to Postiz only with the right host and a valid session. It strips `outreach_session` before Postiz sees the request, and it answers `/__outreach/handoff`. No `forward_auth` or ForwardAuth middleware is needed, so Dokploy's Domains tab is enough. Postiz's open sign-up therefore still reaches only the owner.
- **The browser remote view** keeps going through `outreach`, behind the session. The noVNC client is bundled in the app (`@novnc/novnc`). `outreach` proxies only the `/websockify` connection, with the view key added server-side, and never serves a file from the browser container. So a compromised container can't run script on the app's origin.

On a computer nothing changes: `127.0.0.1:7878`, plain HTTP, and the session cookie without `Secure`.

- **`OUTREACH_POSTIZ_PUBLIC_URL`** is Postiz's public origin. The default is `http://localhost:7809`; `install.sh --domain` writes the Postiz domain. Compose uses it for Postiz's `MAIN_URL`, `FRONTEND_URL` and `NEXT_PUBLIC_BACKEND_URL`, and passes it, with `OUTREACH_PUBLIC_URL`, to `outreach`.
- **Postiz on a computer** stays on `localhost:7809` (R5-7). The one-time hand-off (`fleet/web/handoff.go` today) moves to `internal/api`. It now creates a session of its own for the `localhost` host name, tied to the same owner account and ended by sign-out or a password change, instead of setting the owner key.

## 9. The JSON API

- **Shape:** `/api/...` on the one listener. Agent-scoped routes are `/api/agents/{id}/...`. The handler resolves `{id}` through `host.Agent` (404 if it isn't there) and touches only that instance. Install-wide routes (`/api/overview`, `/api/agents`, `/api/environments`, `/api/publishing`, `/api/resources`, `/api/settings`) read the registry.
- **Handlers stay thin:** parse, call the package, write JSON. They are the template handlers of today with "render" replaced by "write JSON". Validation problems answer 422 with `{"error": {"code": "invalid", "fields": {"name": "Say what this agent is for."}}}`; other errors answer `{"error": {"code": "...", "message": "..."}}`. Error messages never contain secrets, message bodies or email addresses (coding standards §4).
- **Secrets are write-only.** A secret field is sent as a value to set, and comes back only as `{"set": true, "updated_at": "..."}`. No route returns a key, a password or a token.
- **Fresh data:** the app re-fetches on focus and on an interval (TanStack Query, 30 s on overview screens, none on forms). There are no WebSockets.
- **Routes:** each of today's screen routes (architecture-fleet §11, architecture §8) becomes one `GET` returning that screen's data, plus one `POST`, `PATCH` or `DELETE` per action the screen offers today. The exact list is written in each slice task (§15), from the handler it replaces.

## 10. The web app

### 10.1 Stack and layout

- `web/` at the repository root: Vite, React, TypeScript (strict), Tailwind CSS v4, shadcn/ui components copied into `web/src/components/ui`, TanStack Query and React Router.
- `web/embed.go` (package `webui`) embeds `web/dist`. `outreach` serves the files and answers every unknown non-API path with `index.html`, so deep links work.
- **Build:** the Dockerfile gains a Node stage that runs `npm ci && npm run build` before the Go stage. `make build` and CI do the same. `make verify` adds `npm run typecheck` and `npm run test`.
- **Dependencies:** each one is free, open source and named in the task that adds it, and the set stays small: the ones above, plus `lucide-react` for icons and Vitest with Testing Library for tests. No chart library: charts are small SVG components drawn to the design's rules, with `charts.js` from the mockups as the reference.

### 10.2 The shell

One app for everything, as in the mockups. The sidebar has the product mark, an **agent switcher** ("All agents", or one agent) and the navigation for that scope. The top bar has search and the account. Search finds leads by name or domain inside the current agent (today's leads filter, nothing new). It is hidden in "All agents", since no query spans agents' databases. The page sits on the white sheet. On a phone the frame folds away into a 48px top bar with a menu.

### 10.3 Design tokens

From the approved mockups (committed to `design/web/` by CO-152):

- Frame `#f3f7f7`; sheet `#ffffff`; border `#e3e8e9`; text `#131416`; muted `#5d6162`.
- Brand and data hue: teal `#1b6c80`, used only on the main data element of each screen and in the mark.
- Primary button near-black `#15191a`; status pills as pale tints.
- Typeface: IBM Plex Sans 400, 500 and 600, self-hosted (no request to Google Fonts), and one CSS variable so it can change later. Tabular figures on every number.
- Radii: sheet 16, cards 8, controls 6. One 24px gutter. No shadows at rest, no gradients.
- **Signature element:** the sequence strip (sent, planned, reply, cancelled), and the product mark drawn from it.

### 10.4 Screens

Every current screen is rebuilt, grouped as in the mockups:

| Scope | Screens |
|---|---|
| All agents | Overview (mocked), Needs you, Agents (create, pause, delete), Browsers, one browser and its remote view, Publishing, Resources, Settings (account, password, sessions) |
| One agent | Overview, Approvals (mocked), Inbox, Leads, a lead (mocked), Campaigns, a campaign, Posts, Brief, Strategy and its editor, Channels and connections, Costs, System, Experiments, Quality, Suggestions, Settings (profile, countries) |
| Before sign-in | Sign in (mocked), Setup (create the owner account) |
| First run | Set up your first agent (mocked) |

Each screen keeps every fact and action it has today; nothing is dropped in the move. Each task proves its screens with screenshots at 1440, 768 and 390 pixels.

## 11. The rename

"Agent" replaces "bot" in every screen, API route, document and new Go name. Go names that R8 rewrites anyway (`fleet.Bot`, `Slot`, `bots` tables) become `Agent` and `AgentID`. Package names stay (`internal/fleet` remains the registry of agents), so the rename does not churn code R8 does not otherwise touch.

## 12. What is removed

- `internal/web` templates, `static/htmx.min.js` and the render helpers; `internal/fleet/web`. Their handlers' logic moves into the API handlers.
- `internal/fleet/api` and the HTTP side of `internal/fleetclient`.
- In Compose: `bot-1` … `bot-5`, the `bot-N-net` networks, the per-bot volumes and secrets files, ports 7801–7805, and the per-bot tokens and owner keys in `install.sh` and `.env`.
- **Version 1's standalone mode:** `outreach serve` without the host, `outreach service install` (the launchd agent) and its package, `make run`'s single instance, and the "no fleet configured" branches in the safety guard and elsewhere. The registry is always present now, so the guard always asks it. The version 1 e2e tests either move to the host or go.
- `scripts/fleet/upgrade-from-v1.sh`, `docs/runbooks/fleet-install.md`'s move from version 1, and version 1's install runbook.

## 13. Invariants

Kept unchanged: 1–10 and 15 of architecture-fleet §10 and every release's own (R3 to R7).

Rewritten:
- **R8-1 (replaces 11). Agents are strangers.** An agent's database and secrets are opened only by its own instance. No API handler reads one agent's data through another agent's ID, and no query spans agents' databases. The registry reads counts only. One process holds every agent's secrets, which the owner accepted in exchange for running without Docker's create permission.
- **R8-2. An agent acts only as itself.** The in-process registry client is bound to one agent ID when it is built. No call takes an agent ID from its caller.
- **R8-3 (replaces 14). One gate.** Every route except sign-in, setup and the app's static files passes through `auth.Gate`, which checks the session. No handler decides on its own who may see it.
- **R8-4 (replaces 13).** On a computer, the one published port is on `127.0.0.1`. On a server, only Caddy publishes ports, and only 80 and 443.
- **R8-5. Secrets never leave.** No API response, log line or error carries a stored secret.
- **12** stays: the service controls containers only through the proxy, and only those with an `outreach.role` label, now only browsers and publishing.

## 14. Tests and CI

- Go API tests for every route (`httptest`), written test-first: success, not found, invalid, and a cross-agent attempt (an ID of agent A cannot reach agent B's data).
- Sign-in tests: the setup code once only, throttling, session expiry, password change ends other sessions, `reset-password`.
- `internal/e2e` drives the JSON API instead of posting forms. The files that post forms today (about 15) are rewritten. No browser automation in CI.
- The web app: `tsc --noEmit`, and Vitest tests for logic that is easy to get wrong (formatting money and counts, the sequence strip's marks, the agent switcher's routes). Screens are proved by screenshots in each PR, as today.
- CI installs Node, builds the app, then runs `make verify`.

## 15. Tasks, waves and routing

Each task is a vertical slice where it can be: the API routes and the screens for one area in one PR, owning `internal/api/<area>*.go` and `web/src/routes/<area>/`.

**No bridges.** CI stays green on every PR, but the product is not usable between waves 48 and 50. Wave 47 only adds new packages. Waves 48 and 49 are the cut-over:
- the registry moves to agent IDs;
- the host starts agents in-process;
- `internal/fleet/web`, `internal/fleet/api`, the HTTP side of `fleetclient`, the bot containers and the per-bot keys go;
- `internal/web` is unmounted.

The slices in waves 50 and 51 then bring the screens back on the new API; the old handlers stay in `internal/web` as the reference until CO-170, after the e2e suite has moved (CO-169). Nobody uses the product live yet, so this costs nothing and saves two-gate and slot-to-ID shims.

| Wave | Task | Difficulty | Routed to |
|---|---|---|---|
| 47 | CO-151 Sign-in: `internal/auth` | D4 | Claude (xhigh) |
| 47 | CO-172 Faster CI: parallel jobs, docs-only PRs skip the Go suite | D2 | Copilot |
| 48 | CO-152 The web app scaffold (also commits the mockups to `design/web/`) | D3 | Claude (high) |
| 47 | CO-153 The JSON API conventions | D3 | Claude (high) |
| 48 | CO-154 The cut-over, part 1: agents by ID, in-process registry client, slot-only HTTP pieces removed | D4 | Claude (xhigh) |
| 49 | CO-155 The cut-over, part 2: `internal/host`, `outreach serve`, one Compose service, version 1's mode removed | D4 | Claude (xhigh) |
| 50 | CO-156 Overview, Needs you and Agents | D3 | Claude (high) |
| 50 | CO-157 Approvals | D3 | Claude (high) |
| 50 | CO-158 Inbox, Leads and a lead | D3 | Claude (high) |
| 50 | CO-159 Channels and connections, secrets write-only | D4 | Claude (xhigh) |
| 50 | CO-160 Server install and Postiz access | D3 | Claude (high) |
| 50 | CO-161 Campaigns | D2 | Copilot |
| 50 | CO-162 Posts | D2 | Copilot |
| 50 | CO-163 Brief and Strategy | D3 | Claude (high) |
| 50 | CO-164 Costs, System and settings | D2 | Copilot |
| 50 | CO-165 Experiments, Quality and Suggestions | D2 | Copilot |
| 50 | CO-166 Browsers and the remote view | D3 | Claude (high) |
| 50 | CO-167 Publishing, Resources and account | D2 | Copilot |
| 51 | CO-168 First run and a new agent | D3 | Claude (high) |
| 52 | CO-169 The e2e suite drives the JSON API | D3 | Claude (high) |
| 53 | CO-170 Remove the old screens | D2 | Copilot |
| 53 | CO-171 R8 end to end (§16) | D3 | Claude (high) |

Wave 50 is wide; the concurrency caps (5 Claude, 3 Copilot) pace it.

**Copilot profile:** `copilot-auto`, `--agent copilot --model auto`, added to `scripts/orca/profiles.json` with `"copilot": {"model": true, "effort": false}`. On 2026-12-10 the owner's Copilot plan offered only `auto`; every named model answered "not available". If the owner turns on a named model in their Copilot settings, the profile's model changes in that one file.

## 16. Exit check

`TestOwnerRunsSevenAgentsFromTheWebApp` in `internal/e2e`, through the JSON API only:

1. A fresh install. The setup code creates the owner account, and a second use of the code is refused.
2. The owner signs in and creates seven agents. Each gets a distinct `ag_` ID, and all seven run.
3. Agent four's approval is approved through `/api/agents/{id}/approvals`. The email goes out through the safety guard (to the fake mail server).
4. A request with agent two's ID never returns agent four's data.
5. Agent six is deleted. Its data dir is gone, and its do-not-contact entries are still in the shared list.
6. A request without a session gets 401, and a change from another origin gets 403.

A second check, by hand and with screenshots: the stack deployed on the owner's VPS through Dokploy on a subdomain of the owner's domain, set up and signed in over HTTPS. The owner adds the DNS record; the PM deploys only with the owner's go-ahead, and nothing sends.

## 17. Calls made while writing this, for the owner to check

Settled from the code and the existing documents. Any can be changed.

- **Pause** keeps today's meaning (§6.3).
- **A deleted agent's contact holds stay** and lapse by their own rules (§6.3).
- **Search** works inside one agent only (§10.2).
- **Package names:** `internal/host`, `internal/auth`, `internal/api` and `webui` (§6.7).
- **The Postiz hand-off on a computer** creates its own session for `localhost` (§8).
- **No bridges:** the product is unusable between waves 48 and 51, while CI stays green (§15).
- **No automatic backups;** the old docs mentioned them, but none exist (§5).

## 18. Left to the builder

- The exact JSON shapes of each screen's data, written in each slice task from the handler it replaces.
- How the web app is organised inside `web/src`, beyond `routes/<area>/` and `components/ui/`.
- Which shadcn/ui components each screen uses.
- How the Vite dev server proxies to Go during development.
