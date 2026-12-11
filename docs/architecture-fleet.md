# Architecture — the fleet (version 2)

> **From R8,** [architecture-web.md](./architecture-web.md) changes this document: one service runs every agent (formerly bot) with an ID instead of a slot, a sign-in replaces the owner key, and the screens are a React app over a JSON API. Where they differ, architecture-web.md wins.

This document is the **authoritative source of names** for everything around the bots: the fleet service, the containers, the interfaces between a bot and the fleet, and the fleet's own database. What happens inside one bot is still [architecture.md](./architecture.md). What the fleet is for is [PRD-v2.md](./PRD-v2.md).

If a task file and this document disagree, this document wins; tell the coordinator.

## 1. Shape

```
 Mac (Docker Compose)                                          rented server
 ┌───────────────────────────────────────────────────────┐     ┌──────────────┐
 │  fleet  ── every screen: 127.0.0.1:7878, 7801…7805     │     │ mail server  │
 │    │       shared lists, bot register, resource samples│     │ (R3)         │
 │    │ internal API :7870          Docker Engine API     │     └──────▲───────┘
 │    ▼                                  ▲                │            │ SMTP/IMAP
 │  bot-1 … bot-5   each: the version 1 service,          │────────────┘
 │    own database, own secrets, screen via the fleet     │
 │  docker-proxy    limits what fleet may ask Docker      │
 └───────────────────────────────────────────────────────┘
```

- A **bot instance** is the version 1 program, unchanged in what it does, running `outreach serve` in its own container with its own SQLite database.
- The **fleet service** is the same binary running `outreach fleet`. It owns the main screen, the register of bots, the two lists every bot must respect, and the resource history.
- A bot never talks to another bot. Everything shared goes through the fleet.

## 2. Modes and settings

| Variable | Used by | Meaning | Default |
|---|---|---|---|
| `OUTREACH_CONTAINER` | both | `1` allows listening on `0.0.0.0` inside a container. Without it, only loopback is accepted, as in version 1. | unset |
| `OUTREACH_SECRETS` | instance | Path of the secrets file | `<data dir>/secrets.env` |
| `OUTREACH_BOT_SLOT` | instance | This bot's slot, `1` to `5` | unset |
| `OUTREACH_FLEET_URL` | instance | Base URL of the fleet's internal API, for example `http://fleet:7870` | unset |
| `OUTREACH_FLEET_TOKEN` | instance | This bot's own bearer token for calls between it and the fleet (Compose gives `bot-N` the value of `OUTREACH_BOT_N_TOKEN`) | unset |
| `OUTREACH_BOT_1_TOKEN` … `OUTREACH_BOT_5_TOKEN` | fleet | Each bot's own token; the fleet holds all five, a bot only its own | unset |
| `OUTREACH_OWNER_KEY` | both | This service's own owner key (§3, invariant 14). Set, every screen needs it; unset, as in version 1, none does. Compose gives the fleet the value of `OUTREACH_FLEET_OWNER_KEY` and `bot-N` the value of `OUTREACH_BOT_N_OWNER_KEY`; the fleet refuses to start without it | unset |
| `OUTREACH_BOT_1_OWNER_KEY` … `OUTREACH_BOT_5_OWNER_KEY` | fleet | Each bot's owner key, which the fleet sends to that bot's dashboard; the fleet holds all five and refuses to start without any of them, a bot holds only its own | unset |
| `OUTREACH_FLEET_ADDR` | fleet | Main screen | `127.0.0.1:7878` |
| `OUTREACH_FLEET_API_ADDR` | fleet | Internal API, reachable only on the Compose network | `0.0.0.0:7870` |
| `OUTREACH_FLEET_PUBLIC_URL` | instance | The fleet's main screen as the owner's browser reaches it, for the "All bots" link | `http://127.0.0.1:7878/` |
| `OUTREACH_FLEET_DATA_DIR` | fleet | Where `fleet.db` lives | `/data` |
| `DOCKER_HOST` | fleet | The Docker Engine API, through `docker-proxy` | `tcp://docker-proxy:2375` |
| `TZ` | both | The owner's timezone. In a container, "Local" would otherwise mean UTC. | unset |

**Platforms.** The product path runs on macOS and Linux, on 64-bit Intel/AMD and ARM, with any Docker runtime that provides Compose. Nothing in it may depend on macOS, on a desktop session, or on one runtime.

**Standalone mode.** An instance with no `OUTREACH_FLEET_URL` behaves exactly as version 1. Every fleet feature in an instance is switched on by that variable.

**Ports on the Mac**, all bound to `127.0.0.1` only and all published by the fleet: the main screen on `7878`; bot *n*'s dashboard on `7800 + n`, which the fleet passes to that bot (§3). No bot publishes a port. Inside its container every instance, and the fleet's screens, listen on `7878`.

**`.env`**, written by `install.sh` and kept on a re-run, which only adds what is missing: `TZ`, `OUTREACH_BOT_1_TOKEN` … `OUTREACH_BOT_5_TOKEN`, `OUTREACH_FLEET_OWNER_KEY` and `OUTREACH_BOT_1_OWNER_KEY` … `OUTREACH_BOT_5_OWNER_KEY`, each token and key 32 random bytes in hex.

## 3. Containers

| Service | Image | Volume | Label `outreach.role` |
|---|---|---|---|
| `fleet` | the product image, command `outreach fleet` | `fleet-data` at `/data` | `fleet` |
| `bot-1` … `bot-5` | the product image, command `outreach serve` | `bot-N-data` at `/data` | `bot` (and `outreach.slot=N`) |
| `docker-proxy` | a socket proxy limited to listing, inspecting, reading stats, starting, stopping and restarting containers | none | `service` |

- One image, built from the repository's `Dockerfile` for the machine's own processor family: a static Go binary on a minimal base with time-zone data and CA certificates, running as a non-root user. While the repository is private, the install builds it from source; published images come with distribution.
- Keys and passwords are entered on screen and kept in each bot's own volume (§8.1). The `./secrets/bot-N.env` mount remains as an optional way to supply them.
- All five bot containers are defined. The fleet stops the containers of empty slots and starts one when a bot is created in its slot.
- Each bot's secrets file is mounted read-only from `./secrets/bot-N.env` on the Mac to the path in `OUTREACH_SECRETS`.
- Every service restarts unless stopped.
- **Networks.** `control` joins `fleet` and `docker-proxy` only. Each bot has its own network, `bot-N-net`, shared only with `fleet`. A bot reaches the fleet's internal API and the internet, never another bot or the Docker proxy (invariants 11 and 12). Networks are defence in depth, not the boundary: on Docker Desktop and OrbStack a container can reach the host's `127.0.0.1`-published ports through `host.docker.internal`, with any `Host` it likes. Bots are kept apart by credentials: each bot holds only its own token (CO-043), and every screen needs the fleet's owner key, which only the owner's browser holds (CO-044).
- **Only the fleet receives the owner's browser (CO-044).** A browser sends a host's cookies to every port of that host (RFC 6265bis §8.5), and every `*.localhost` name resolves to this machine, so any service that answered the browser on some port would collect its keys. Compose therefore publishes `127.0.0.1:7878` and `127.0.0.1:7801` … `7805` all on the fleet's one listener, and no bot publishes a port. The fleet tells the screens apart by the port in `Host`: `780n` goes to bot *n*'s dashboard at `http://bot-n:7878`, anything else to the main screen. On a bot's port the fleet answers `/healthz` itself, never passes on `/fleet/v1/` (404), keeps the browser's `Host` and `Origin` so the bot's own `web.Gate` judges them as before, drops the browser's `Cookie` and sends `outreach_owner=<bot n's key>` instead, drops `Set-Cookie` from the bot's answer, and shows "This bot is stopped. Start it from the fleet." when the bot does not answer.
- **The owner key.** The browser holds one credential: the cookie `outreach_owner` (`web.OwnerCookie`) holding the fleet's key, `HttpOnly`, `SameSite=Strict`, `Path=/`, for 400 days. It gets it from the one link `install.sh` prints, `http://127.0.0.1:7878/?key=<OUTREACH_FLEET_OWNER_KEY>`, which `scripts/fleet/open.sh` prints again: on a `GET` with `key`, `web.Gate` sets the cookie when the key is right (a constant-time compare) and answers 303 to the same path and query without it. The cookie opens every port, all of them the fleet's, and "Open its dashboard" carries no key. A bot sees only its own key, from the fleet; a bot reaching the published ports through `host.docker.internal` with a forged `Host` holds no key that opens a screen. Without the key the page says, in plain words, how to get the link again.
- **The fleet's screens refuse bots.** The fleet joins every `bot-N-net`, so its listener is reachable from bots, where a forged `Host` and `Origin` would pass the loopback and same-origin rules. On every port it therefore answers 403 to any request whose source address belongs to a bot container (from the Docker listing; `fleet/app.IsBotAddr`). Published-port traffic never comes from a bot's address, and every bot service drops all capabilities (`cap_drop: [ALL]`), so a bot cannot forge its source address.
- Later releases add containers with roles `service` (search, page reading, publishing) and `env` (browsers).

## 4. Packages

All under `internal/`. The first six are new code for the fleet service; the last two are what an instance gains.

| Package | Responsibility |
|---|---|
| `fleet` | `fleet.db`: migrations, the bot register, the shared do-not-contact list, the contact register, resource samples, fleet events |
| `fleet/api` | The internal HTTP API that instances call (§6) |
| `fleet/docker` | A small client for the Docker Engine API: list, stats, start, stop, restart |
| `fleet/sampler` | Reads stats every 15 seconds and stores samples |
| `fleet/app` | Builds the fleet service, polls each instance's summary, and runs bot lifecycle |
| `fleet/web` | The fleet's screens |
| `fleetclient` | What an instance uses to call the fleet: check, suppress, claim. Also declares the JSON shapes both sides share. |
| `summary` | Computes an instance's summary for the fleet from its own database |
| `secrets` | An instance's keys and passwords: write-only storage in its volume (§8.1) |
| `fleet/start` | The starting points for a new bot (PRD-v2 §6.4), as embedded data |

A fleet package never opens an instance database, and no instance package imports `fleet`. `fleetclient` is the only package both sides import.

### 4.1 Exported interfaces

```go
// fleetclient (imported by instances and by fleet)
type Goal string // "book_calls" | "get_signups" | "grow_audience"
type Suppression struct{ Slot int; Kind /* "email"|"domain" */, Value, Reason string }
type CheckRequest struct{ Slot int; To, Domain, Name, Country string }
type CheckResult struct{ Allowed bool; Reason /* ""|"suppressed"|"held" */ string; HolderSlot int; HeldUntil time.Time /* when a "held" lapses; zero when the holder's lead replied, and for every other answer */ }
type Claim struct{ Slot int; Email, Domain string; At time.Time; Replied bool }
type Summary struct{ /* §7 */ }
type Configure struct{ Name string; Goal Goal; Identity settings.OwnerProfile; BudgetMicros int64; Countries []string }
var ErrUnreachable error   // transport error, timeout or 5xx
var ErrUnauthorized error  // 401; any other 4xx is a plain error wrapping the status
func New(baseURL, token string, slot int, hc *http.Client) *Client
func (c *Client) Check(ctx, r CheckRequest) (CheckResult, error)
func (c *Client) Suppress(ctx, s Suppression) error
func (c *Client) Claim(ctx, cl Claim) (CheckResult, error)

// fleet
type Bot struct {
    Slot                  int    // 1..5
    Slug, Name            string
    Goal                  fleetclient.Goal
    Brief                 string
    Container             string // "bot-1"
    Port                  int    // 7801..7805
    BudgetMicros          int64
    CreatedAt, ArchivedAt time.Time
}
type Sample struct{ At time.Time; Container string; CPUMilli int; MemBytes, RxBytes, TxBytes int64 } // CPUMilli: tenths of a percent
func Open(ctx, path string, c clock.Clock) (*Store, error) // applies fleet migrations; c measures the 30 days
var ErrFreeMailDomain, ErrNoFreeSlot, ErrInvalid error // ErrInvalid: bad kind, slot or address, or a zero Claim.At (API 400)
func (s *Store) Bots(ctx) ([]Bot, error)
func (s *Store) Bot(ctx, slot int) (Bot, bool, error)
func (s *Store) FreeSlot(ctx) (int, bool, error)
func (s *Store) SaveBot(ctx, b Bot) error
func (s *Store) ArchiveBot(ctx, slot int) error
func (s *Store) Suppress(ctx, e fleetclient.Suppression) (added bool, err error)
func (s *Store) Check(ctx, r fleetclient.CheckRequest) (fleetclient.CheckResult, error)
func (s *Store) Claim(ctx, c fleetclient.Claim) (fleetclient.CheckResult, error)
func (s *Store) AddSamples(ctx, samples []Sample) error
func (s *Store) Samples(ctx, container string, since time.Time) ([]Sample, error)
func (s *Store) PruneSamples(ctx, before time.Time) (int64, error)
func (s *Store) RecordEvent(ctx, kind string, slot int, detail map[string]any) error

// fleet/docker
type Container struct{ Name, State string; Labels map[string]string; StartedAt time.Time }
type Stats struct{ CPUMilli int; MemBytes, RxBytes, TxBytes int64 }
func New(host string, hc *http.Client) *Client
func (c *Client) List(ctx) ([]Container, error) // containers with an outreach.role label
func (c *Client) Stats(ctx, name string) (Stats, error)
func (c *Client) Start(ctx, name string) error
func (c *Client) Stop(ctx, name string) error
func (c *Client) Restart(ctx, name string) error

// fleet/app: the main screen is passed in, because fleet/web imports fleet/app. At start, with an empty register,
// bot-1 is adopted only when its summary shows it is set up (Setup.Model or Setup.Sender): a version 1 bot always
// has its secrets file, a fresh one has neither, so a fresh install reaches the first run.
func (a *App) Run(ctx, screen http.Handler) error
func (a *App) Samples(ctx, container string, since time.Time) ([]fleet.Sample, error) // resource history for the screens
func (a *App) Prepare(ctx) error  // Run's start steps (first List, empty slots, adopting bot-1); Run calls it
func (a *App) Refresh(ctx)        // one poll round and one sampler round, as the tickers do; lets a test drive the fleet without sleeping
func (a *App) API() http.Handler  // the internal API Run serves
// fleet/sampler: func (s *Sampler) RunOnce(ctx), the existing round

// settings: the countries a bot may target (the New bot picker and code validation)
func TargetCountries() []Country

// fleet/web: App is a small interface declared here (the app methods the screens use), satisfied by *fleet/app.App
func New(app App, c clock.Clock, keys Keys, rt http.RoundTripper) http.Handler // also answers GET /healthz with 200 {"ok":true} for the image's HEALTHCHECK;
// on ports 7801…7805 it passes the owner's requests to that bot's dashboard through rt (§3)
type Keys struct { Fleet string; Bots [5]string } // OUTREACH_OWNER_KEY and OUTREACH_BOT_N_OWNER_KEY

// web (instance and fleet): the one gate (invariant 14); web.Deps also gains OwnerKey string, from OUTREACH_OWNER_KEY
func Gate(key string, next http.Handler) http.Handler
const OwnerCookie = "outreach_owner"

// web (instance): web.Deps also gains FleetPublicURL string, set only when OUTREACH_FLEET_URL is set
// (from OUTREACH_FLEET_PUBLIC_URL, default http://127.0.0.1:7878/); the frame shows the bot's name and "All bots" only then.

// summary
func New(db *sql.DB, st *settings.Store, g *safety.Guard, c clock.Clock, file config.Secrets, sec *secrets.Store) *Service // the store wins; file is version 1's fallback
func (s *Service) Now(ctx) (fleetclient.Summary, error)

// safety (added for the summary): the same single cap formula as EffectiveCap, for at's local day
func (g *Guard) EffectiveCapAt(ctx, channel, action string, at time.Time) (limit int, ramping bool, err error)

// settings (instance): plain strings, because fleetclient imports settings; web converts to fleetclient.Goal
func (s *Store) BotName(ctx) (string, error)
func (s *Store) BotGoal(ctx) (string, error)
func (s *Store) SetBot(ctx, name, goal string) error // an unknown goal is refused

// web (instance): web.Deps also gains FleetToken string, BotSlot int and Summary *summary.Service;
// wire.go reads OUTREACH_FLEET_TOKEN and OUTREACH_BOT_SLOT from the environment.

// config (instance and fleet). Version is set by main from -ldflags (main.version), never by Load.
type Config struct{ DataDir, DBPath, SecretsPath, Addr string; Container bool; Version string }

// web (instance): web.Deps gains these two fields; wire.go fills them from config.Config.
//   Container bool   // ListenAndServe accepts any address only when true
//   Version   string // returned by GET /healthz; matches `outreach version`
```

## 5. The fleet database

Same conventions as architecture §4: integer keys, times in UTC milliseconds ending `_at`, money in millionths of a dollar ending `_micros`, JSON as text ending `_json`.

| Table | Columns |
|---|---|
| `bots` | `slot` PK (1–5), `slug` unique among active bots (partial index `WHERE archived_at IS NULL`), `name`, `goal`, `brief`, `container`, `port`, `budget_micros`, `created_at`, `archived_at` NULL |
| `suppressions` | `id`, `kind` (`email`,`domain`), `value` (normalised), `reason`, `slot`, `created_at`. UNIQUE `(kind, value)`. No UPDATE or DELETE, enforced by triggers. |
| `contacts` | `id`, `kind` (`email`,`domain`), `value` (normalised), `holder_slot`, `first_at`, `last_at`, `replied`. UNIQUE `(kind, value)`. |
| `samples` | `at`, `container`, `cpu_milli`, `mem_bytes`, `rx_bytes`, `tx_bytes`. Index `(container, at)`. Kept 7 days. |
| `events` | `id`, `at`, `kind`, `slot` NULL, `detail_json`. Append-only. |

Event kinds: `bot.created`, `bot.updated`, `bot.started`, `bot.stopped`, `bot.archived`, `suppression.added`, `contact.claimed`, `send.refused`, `instance.unreachable`, `instance.reachable`.

**Who records which event.** The store records `bot.created`, `bot.updated` and `bot.archived` (with the row's slug, name, goal, brief, budget and `created_at`) in the same transaction as `SaveBot` / `ArchiveBot`, plus `suppression.added`, `contact.claimed` and `send.refused`. The fleet service (`fleet/app`) records `bot.started`, `bot.stopped` and the `instance.*` events. No event detail holds an email address or domain.

**Bot register.** `FreeSlot` returns the lowest slot that is empty or archived. `SaveBot` into an active slot updates it and keeps `created_at`; into an empty or archived slot it writes a fresh row; a slot outside 1–5 is `ErrNoFreeSlot`. `Bots` and `Bot` return active bots only; an archived bot's history lives in `events`.

## 6. Fleet internal API (instances call the fleet)

Every request carries `Authorization: Bearer <that bot's own token>`. The token identifies the slot: a missing or unknown token is 401, and a body whose `Slot` is not the token's slot is 403 and writes nothing. Bodies are JSON.

| Call | Body | Answer |
|---|---|---|
| `POST /api/v1/check` | `CheckRequest` | `CheckResult` |
| `POST /api/v1/suppressions` | `Suppression` | 204; 422 for a free-mail domain |
| `POST /api/v1/contacts` | `Claim` | `CheckResult`: `Allowed` false with `Reason` `held` when another slot holds it |

**Check rules**, first match wins:

1. `To`, or the domain of `To` when it is not a free-mail domain, is on the shared do-not-contact list → `suppressed`.
2. `To` or `Domain` is in the contact register, held by another slot, and that holder's lead replied or its `last_at` is under 30 days ago → `held`, with `HolderSlot` and `HeldUntil`: the latest `last_at` of those holds plus 30 days, or zero when a holder's lead replied.
3. Otherwise allowed.

A malformed request is 400 (`fleet.ErrInvalid`).

**Claim rules.** `Claim.At` is required: the send time, or the reply time for a `Replied` claim. `first_at` and `last_at` come from it, and `last_at` never moves backwards. A claim by the current holder updates `last_at` and may set `replied`. A claim on a free value, or on one whose holder's 30 days have passed without a reply, makes the caller the holder. `replied` never goes back to false.

## 7. Instance API (the fleet calls an instance)

Served by the instance under `/fleet/v1/`, only when `OUTREACH_FLEET_TOKEN` is set, with that bot's own token (the fleet holds each bot's). These paths skip the loopback-host rule (the fleet reaches an instance by its container name); every other path keeps it.

| Call | Purpose |
|---|---|
| `GET /fleet/v1/summary` | `Summary`, below |
| `POST /fleet/v1/configure` | `Configure`: sets the bot's name and goal, its identity (version 1's owner profile), its daily budget and its countries |
| `POST /fleet/v1/pause`, `POST /fleet/v1/resume` | Sets the instance's `paused` setting |
| `POST /fleet/v1/connections/model` | `{base_url, key, models: {task: model}, test}`: stores the key in the instance's `secrets` store, the address in `llm_base_url`, and merges `models` into `llm_models`. With `"test": true` it only tests and stores nothing. Answers 200 `{ok, detail}` (`ok` false when the test fails, and nothing is stored), or 400 `{ok: false, detail}` for invalid input. |
| `POST /fleet/v1/connections/mailbox` | `{way, address, login, password, imap_addr, smtp_addr, test}`: the same, for the bot's one mailbox; the password goes to the store, the rest to setting `mailbox` |
| `GET /healthz` | 200 with `{"ok":true,"version":…}`; no token; any host |

```go
// fleetclient
type Summary struct {
    Slot            int
    Name, Goal      string
    State           string // "running" | "paused"
    Version         string
    StartedAt       time.Time
    LastError       *SummaryError // At, Text; nil when none in 24 hours
    Today           struct{ LeadsFound, EmailsSent, EmailCapacity, Replies, Positive int }
    NeedsYou        struct{ Approvals, Urgent, Replies, Alerts, UnresolvedSends int }
    TokensToday     struct{ In, Out int64 }
    CostTodayMicros int64
    BudgetMicros    int64
    Cost30dMicros   int64
    Positive30d     int
    LeadSupply      struct{ QualifiedWaiting, CapacityTomorrow int }
    Senders         struct{ Healthy, Ramping, Paused int }
    Setup           struct{ Model, Sender bool } // which connections this bot has
}
```

**Countries in `configure` only narrow.** Every seeded country not in `Countries` gets `email_mode` `off` (note: "Not one of this bot's countries"); a listed country keeps its current mode; an unknown code or an empty list refuses the whole call with 400 and saves nothing. The fleet never turns a country on; that stays an owner action on the bot's Countries screen (invariant 15).

The two connection calls exist so the first run can be one flow on the fleet screen. The fleet passes the values straight through to the instance and never stores or logs them.

A summary carries counts and money only. It never carries a lead's name, an address or message text.

A bot whose container is not running has state `stopped` on the fleet screen; that state is the fleet's, read from Docker, not the instance's.

## 8. Instance settings added

| Key | Type | Default |
|---|---|---|
| `bot_name` | string | empty |
| `bot_goal` | string, one of the `fleetclient.Goal` values | `book_calls` |
| `fleet_suppression_cursor` | id of the last local suppression sent to the fleet | `0` |
| `fleet_handle_cursor` | id of the last local **handle** suppression sent to the fleet; walked only when the guard is built `WithSignals` (CO-118), so handle entries made before then still go once | `0` |
| `fleet_claim_cursor` | id of the last `send.succeeded` or `reply.received` action whose claim got a definite answer (allowed or held) from the fleet | `0` |
| `llm_base_url` | string: the model provider's address, any service that speaks the OpenAI chat-completions interface | `https://openrouter.ai/api/v1` |
| `mailbox` | `settings.Mailbox{Way, Address, Login, IMAPAddr, SMTPAddr}`: the mailbox's details, never its password. `Way` is `gmail` or `other`; `own_server` is refused until R3. | empty: use version 1's secrets file |

Which first-run steps are done is read from `Summary.Setup` (the secrets store), never from a setting of its own.

### 8.1 Keys and passwords

```go
// secrets
type Name string // "model_key" | "mailbox:<address>"
func Open(dataDir string) (*Store, error)            // <data dir>/secrets.json, mode 0600, created on first Set
func (s *Store) Set(name Name, value string) error   // atomic replace; an empty value is refused
func (s *Store) Get(name Name) (string, bool)        // for the model client and the email channel only
func (s *Store) Has(name Name) bool                  // all a screen may ask
func (s *Store) SetAt(name Name) time.Time           // when it was last set, for "Set on 3 Dec"
func (s *Store) Delete(name Name) error

// llm
func WithSecrets(st *secrets.Store) Option                                  // the key is read from the store on every call
func Probe(ctx, baseURL, key, model string) (status int, err error)        // one tiny request for the model test; logs nothing
func (c *<client from NewOpenRouter>) ProbeKept(ctx, baseURL, model string) (status int, err error) // the same test with the kept key, chosen by the client's one rule (keyFor); no key value leaves llm

// channel/email
func (c *Channel) Test(ctx, m settings.Mailbox, password string) error     // signs in over IMAP and SMTP, sends nothing
// Health is unchanged: IMAP only, because it runs on every Channels page view.

// web (instance): web.Deps also gains Secrets *secrets.Store, SecretsFile config.Secrets, Mailbox *email.Channel.
```

- A value from this store wins over the same value in the `OUTREACH_SECRETS` file, so version 1's file keeps working.
- No handler, template, log line, action or error ever carries a value. Screens show only that a value is set and when.
- A changed key takes effect on the next model call or mail connection, without a restart.
- **A kept secret only goes back to where it was saved for.** Version 1's `OPENROUTER_API_KEY` is sent only to `https://openrouter.ai/api/v1`; the store's `model_key` only to the saved `llm_base_url`. A model test with an empty key field reuses the kept key only for the saved address, and saving a new `llm_base_url` without typing a key deletes the kept `model_key`. A mailbox test or save with an empty password reuses the kept password only for the unchanged saved mailbox (same address, login, IMAP and SMTP addresses); otherwise it asks for the password. `llm.Probe` follows no redirects. Private and local addresses are allowed, because a model running on the owner's machine is a supported provider and no provider reply is ever shown.

The goal changes what the last pipeline stage is called on screen: "Call booked" for `book_calls`, "Signed up" for `get_signups`. With `grow_audience`, the email channel cannot be turned on.

## 9. How a send changes

Architecture §9 invariant 1 gains one step. With a fleet configured, `safety.Guard.Authorize` calls `fleetclient.Check` after the local do-not-contact check and before the country check:

- not allowed → the send is blocked with reason `fleet_suppressed` or `fleet_held`; `fleet_suppressed` also adds the address to the local list, and `fleet_held` retries at the answer's `HeldUntil` when it is set;
- the fleet cannot be reached → blocked with reason `fleet_unreachable` and a retry time five minutes on. **A bot never sends without the fleet's answer.**

After a send is confirmed, the instance claims the address and the lead's domain. When a reply arrives, it claims again with `Replied` true. The `fleet.sync` job also walks `send.succeeded` and `reply.received` actions after `fleet_claim_cursor` and claims each one, so a claim lost while the fleet was down is made later; repeating a claim is harmless.

`Begin` asks the fleet again at its start, before its transaction: the instance database has one connection, so an HTTP call inside the transaction would stall it. A refusal or an unreachable fleet there is `ErrNotNow`. In the sequence runner, `fleet_suppressed` ends the enrolment as `suppressed`; `fleet_held` waits for the hold to lapse at `HeldUntil`, where the send is checked again in full, and ends the enrolment with reason `fleet_held` when `HeldUntil` is zero because the holder's lead replied; and `fleet_unreachable` waits for its retry time.

`Guard.Suppress` also sends email and domain entries to the fleet. Entries made while the fleet was down, and every entry that existed before the instance joined a fleet, are sent at start and every five minutes, in id order from `fleet_suppression_cursor`.

## 10. Invariants added

These join architecture §9.

9. **Ask the fleet first.** With a fleet configured, no message is sent without an allowed answer from `POST /api/v1/check` for that message.
10. **Shared lists only grow.** Nothing deletes or edits a shared do-not-contact entry.
11. **Bots are strangers.** A bot's database, secrets and network identity are never read by another bot; the fleet reads counts only. No bot holds a credential that opens another bot or the fleet's screens.
12. **The fleet controls containers through the proxy only**, and only containers carrying an `outreach.role` label.
13. **Everything still binds to the machine itself.** Published ports are on `127.0.0.1`; the internal API is not published at all.
14. **One gate.** Every screen of the fleet and of every instance passes through one exported middleware, `web.Gate(key, next)`: this machine only, the owner's key when one is set (the `outreach_owner` cookie, §3), same-origin for changes, and never framed (`X-Frame-Options: DENY`, `Content-Security-Policy: frame-ancestors 'none'`). Running the product on a rented server later replaces that one function with a sign-in; no handler makes its own decision about who may see it.
15. **Guardrails are not settings.** No screen, file, variable or flag turns off the opt-out line, the do-not-contact lists, the caps, the country rules or the stop-on-challenge rule.

## 11. Fleet screens

Served by `fleet/web` on `OUTREACH_FLEET_ADDR`, with the same origin rule as an instance's dashboard and the same embedded stylesheet. The designs are in [`design/`](../design/README.md).

| Route | Screen | Design file |
|---|---|---|
| `GET /` | Fleet | `fleet.html` |
| `GET /bots/{slot}` | One bot | `fleet-bot.html` |
| `GET /bots/new`, `POST /bots` | New bot, from a starting point | `fleet-new-bot.html` |
| `GET /welcome`, `POST /welcome/{step}` | The first run: shown instead of Fleet while no bot exists, and reachable per bot until its model and sender are connected | `fleet-welcome.html` |
| `POST /bots/{slot}/{pause,resume,start,stop}` | Bot controls | buttons on the two screens above |
| `POST /pause-all`, `POST /resume-all` | Pause or resume sending on every bot | button on Fleet |
| `GET /needs-you` | Everything waiting on the owner, across bots | the "Needs you" card, as a full list |
| `GET /resources` | CPU, memory and network per container over 24 hours and 7 days | the "Containers" card with a chart per container |

An instance adds one screen for its keys and senders: `GET /settings/connections`, `POST /settings/connections/model`, `POST /settings/connections/model/test`, `POST /settings/connections/mailboxes`, `POST /settings/connections/mailboxes/{id}/test` (design file `connections.html`).

"Open its dashboard" links to the bot's own address, `http://127.0.0.1:780N/`, which the fleet answers and passes to that bot (§3); the link carries no key. An instance in a fleet shows its bot's name under the product mark and an "All bots" link to the fleet's address.

## 12. Upgrading from version 1

1. Stop and remove the launchd service (`outreach service uninstall`).
2. Copy the version 1 data directory into the `bot-1-data` volume and its `secrets.env` to `./secrets/bot-1.env`.
3. Start the stack. Bot 1 opens the copied database unchanged, sends its do-not-contact entries to the fleet, and appears on the fleet screen.

The launchd path stays in the code for standalone use; the fleet does not use it.

## 13. R3: email in volume

PRD-v2 §9 and §10. Instance-side names unless a line says "fleet". A bot with one mailbox behaves exactly as version 1: its configured mailbox becomes a pool of one.

### 13.1 Packages and tables

New packages:
- **`pool`** (after `settings`, before `safety`): the mailbox register, health and domains.
- **`mailcheck`** (after `sitecheck`): DNS preflight and blocklist lookups. It imports only the standard library, so `pool` may import it.

Instance migration `0002`, the only R3 instance migration:

| Table | Columns |
|---|---|
| `mailboxes` | `id`, `way` (`gmail`, `other`, `own_server`), `address` UNIQUE, `login`, `imap_addr`, `smtp_addr`, `domain`, `cap_per_day`, `status` (`ok`, `paused`, `removed`), `pause_reason`, `paused_at`, `resumed_at`, `ramp_started_at`, `inbox_cursor_at`, `created_at` |
| `mailbox_events` | `id`, `mailbox_id`, `kind` (`bounce`, `stop`, `refusal`), `message_id`, `names_server`, `at`. UNIQUE `(kind, message_id)`. Append-only. |
| `mail_domains` | `domain` PK, `dkim_selector`, `checked_at`, `dns_ok`, `result_json`, `test_sent_at`, `test_passed_at` |

- **New columns:** `messages.mailbox_id`; `send_ledger.mailbox_id`, indexed with `intent_at`; `campaigns.trust` (`review_all` or `trusted`, default `review_all`); `campaigns.trust_since_at`.
- **New kind:** `approval_items.kind` gains `spot_check`, which is free text, so no constraint changes.
- **Passwords** stay in the secrets store as `mailbox:<address>` (§8.1).

**Settings:**
- `mail_server` = `settings.MailServer{Host, IPv4}`: the owner's server, for own_server mailboxes.
- **`email_ramp`** applies per mailbox: from 5 a day, reaching the mailbox's `cap_per_day` over 21 days (PRD-v2 §9.1).
- **`cap_per_day` defaults by way:** `gmail` 20, `other` 20, `own_server` 30. The owner may change it on screen, between 1 and 50.
- **Follow-up and reply caps** in `caps` apply per mailbox. **The `caps` email first-contact value no longer applies to a mailbox:** each mailbox's `cap_per_day` and its ramp do.
- **Old keys:** `mailbox`, `ramp_started_at` and `inbox_cursor_at` are read only by `pool.Adopt`, which creates mailbox 1 from them once. From CO-061 on, no screen writes the `mailbox` setting. A new password for a mailbox already in the pool replaces the kept one only after that mailbox's test passes.

### 13.2 Exported names

```go
// pool
type Mailbox struct{ /* the row */ }; type Domain struct{ /* the row */ }; type Event struct{ MailboxID int64; Kind string; MessageID int64; NamesServer bool }
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, n *notify.Notifier, c clock.Clock) *Service
func (s *Service) Adopt(ctx, file config.Secrets) error                 // idempotent
func (s *Service) List(ctx) ([]Mailbox, error); Get(ctx, id) (Mailbox, error); Add(ctx, m Mailbox) (int64, error); Remove(ctx, id) error
func (s *Service) Sendable(ctx) ([]Mailbox, error)                      // ok, and Ready
func (s *Service) Ready(ctx, id) (bool, string, error)                  // own_server needs its domain's preflight
func (s *Service) Record(ctx, e Event) (pausedFor string, err error)    // health is checked in the same transaction
func (s *Service) Pause(ctx, id, reason) error; PauseServer(ctx, reason) error; Resume(ctx, id) error // Resume: owner only
func (s *Service) Domains(ctx) ([]Domain, error)
func (s *Service) SetInboxCursor(ctx, id int64, at time.Time) error // CO-065
// message: Message.MailboxID int64 (0 is NULL), CO-065
func (s *Service) HandlePreflight(c *mailcheck.Checker) jobs.Handler   // payload {domain, dkim_selector}; the selector is stored in mail_domains
func (s *Service) HandleServerCheck(c *mailcheck.Checker) jobs.Handler // daily; a no-op without an own_server mailbox

// mailcheck
func New(r Resolver) *Checker
func (c *Checker) Domain(ctx, domain, selector, serverHost, serverIPv4 string) (Result, error) // MX, SPF, DKIM, DMARC, PTR; no settings import
func (c *Checker) Blocklists(ctx, ipv4 string) ([]Listing, error)

// safety:  Send.MailboxID; WithPool(p); MailboxCap(ctx, id, action, at); NextSlotFor(ctx, id, action); action "preflight_test"
// channel: Outbound.MailboxID; Inbound.MailboxID, Inbound.Refused, Inbound.RefusedIPs
// email:   Config.Pool; FetchMailbox(ctx, id, since)   // a preflight test is an ordinary Outbound with MailboxID
//          HealthMailbox(ctx, id) channel.Health; Health covers the pool when Config.Pool is set: ok while any mailbox
//          with status ok (Ready or waiting only for its preflight) signs in, so a bot whose mailboxes are all own_server
//          can turn email on and send its preflight test; sends from a mailbox that isn't Ready stay refused (mailbox_not_ready) (CO-061)
// fleetclient: Summary.NeedsYou.SpotChecks int; paused mailboxes come from Summary.Senders.Paused (CO-061)
// web (instance): Deps.Pool *pool.Service, Deps.Sequences *sequence.Runner (CO-061)
// sequence: (*Runner).SendPreflightTest(ctx, mailboxID, to) // runs Authorize(preflight_test) -> Begin -> Send -> Confirm (invariant 1)
// approval: SetTrust(ctx, campaignID, level, cause); ReviewAll(ctx, cause); Trust(ctx, campaignID) (level string, streak int, err error); Item.FactsMatched
```

- **Job kinds:** `mailbox.preflight {domain, dkim_selector}`, run from the owner's button; `mailserver.check`, daily while an own_server mailbox exists.
- **Action types:** `mailbox.added`, `mailbox.removed`, `mailbox.paused`, `mailbox.resumed`, `preflight.checked`, `preflight.test_sent`, `preflight.test_confirmed`, `mailserver.checked`, `campaign.trust_changed`, `draft.checked`.
- **Block reasons:** `mailbox_paused`, `mailbox_not_ready`, `server_cap`, `preflight_to_lead`, and from the fleet `fleet_server_cap` and `fleet_server_paused`.
- **Enrolment stop reasons:** `mailbox_removed`, `spot_check_rejected`.
- **Pause reasons:** `bounces`, `stop_requests`, `refused`, `server_refused`, `blocklisted`, `login_rejected`.

### 13.3 Rules

- **Spread.** When a sequence's first step is scheduled, it takes the sendable mailbox with the most first-contact room today, and every message of that enrolment carries that `mailbox_id`. Only an unsent first step may move to another mailbox.
- **A conversation stays put.** Follow-ups use the enrolment's mailbox. A reply uses the mailbox the inbound message arrived at.
- **Per mailbox.** Each mailbox has its own cap, ramp, usage, 90-second gap, next slot, one dispatch per tick, refresh before a send, and IMAP cursor.
  - `EffectiveCap` and `EffectiveCapAt` return the sum over sendable mailboxes.
  - A rejected login pauses only that mailbox (`login_rejected`).
- **Server-wide ramp (proposal).** First contacts from all own_server mailboxes together start at 20 a day and rise in a straight line to 300 a day over 42 days, counted from the earliest `ramp_started_at` among own_server mailboxes. Each bot enforces it locally (`server_cap`); the fleet enforces it across bots (`fleet_server_cap`, CO-063).
- **Health.** Counted over the window from the later of 7 days ago and the mailbox's last resume. A mailbox pauses and the owner is told when it has:
  - at least 5 bounces that are over 5% of its confirmed sends; or
  - at least 5 stop requests that are over 3% of the people it contacted; or
  - any refusal as spam or blocklisted.
- **Refusals that name the server** (owner, 2026-12-01, #213). A refusal that names `mail_server.IPv4` pauses only the mailbox it came to (`refused`), because one lead could forge it.
  - **When every own_server mailbox pauses** (`PauseServer`, `server_refused`, reported to the fleet): refusals naming the server come from two different receiving domains within the window, or the daily blocklist check lists the server.
  - **The window** runs from the later of 7 days ago and the most recent resume of an own_server mailbox.
  - **A receiving domain** is the domain of the refused message's `to_addr`.
  - **An unknown or refused lookup answer** pauses nothing; it is shown.
- **Resume.** Only `pool.Resume`, from the owner's button. **A paused mailbox sends nothing, replies included**; waiting replies stay visible.
- **Trust after a pause.** A pause for stop requests returns that bot's campaigns to review all. A pause for bounces does not.
- **Preflight.** An own_server mailbox is not Ready until its domain has `dns_ok` (MX, SPF, DKIM, DMARC, and a PTR that resolves back to the server) and `test_passed_at`.
  - The owner presses "Send a test". `sequence.Runner.SendPreflightTest` sends one message through `safety.Guard` with action `preflight_test`, which is allowed only to an address the owner types that belongs to no lead and is not suppressed.
  - The test is outside the caps and limited to one per domain per hour.
  - It takes the full guard path but has no lead or message, so it writes **no `send_ledger` row**. `Begin` records `preflight.test_sent` (the domain and mailbox, never the address at Info), and the hourly limit reads that action. `Confirm` and `Fail` record only the outcome: no fleet claim and no ramp start.
  - A test to an address that belongs to a lead is refused with `preflight_to_lead`.
  - The owner confirms on screen that it arrived.
  - Invariant 1 therefore holds for test messages too.
- **Blocklists.** `mailserver.check` looks up the server's IPv4 once a day, only on public blocklists whose current terms allow free use like this one. Any list that needs a paid licence, a key, or a non-commercial user is left out (CO-050 confirms the terms).
- **Trust** (PRD-v2 §10):
  - **Becoming trusted:** a campaign becomes `trusted` when its last 20 owner-decided sequences since `trust_since_at` were all approved without an edit.
  - **What a trusted draft needs:** the code checks, no missing facts (already enforced by drafting), and a fact check (`draft.checked`, the model task `review`). The fact check matches every factual statement to stored evidence or the bot's identity. Any unmatched statement, or an answer it can't parse, makes the draft wait.
  - **Spot checks:** one in ten trusted sequences is also queued as a `spot_check` item, shown as already sent.
  - **Back to review all:** when a spot check is edited or rejected, when a mailbox pauses for stop requests, when the owner presses the button, or when the campaign's steps or variants change.
- **Replies always wait for the owner.** For email, trust replaces `auto_mode`. The Sending screen no longer offers the email auto-approve switches, and nothing approves an email reply automatically.
- **Deferred:**
  - The mail server's queue and deferred-mail view needs a login to the server, which no agent may hold.
  - A per-mailbox address table on the fleet screen; summaries keep counts.

### 13.4 One mail server across the fleet (CO-063)

- **Fleet migration `0002`:** `server_sends` (`server_ipv4`, `day`, `count`), `server_claims` (`slot`, `message_id`; both columns are the primary key, so a repeated claim counts once), and `server_pauses` (`id`, `server_ipv4`, `reason`, `paused_at`, `resumed_at` NULL).
- **`fleetclient.CheckRequest`** gains `ServerIPv4` (`mail_server.IPv4` for an own_server mailbox, else empty, and then the server rules are skipped), `Action`, and `Day` (the bot's local day). `CheckResult.Reason` gains `server_paused` and `server_cap`, which the guard maps to `fleet_server_paused` (no retry; the owner lifts it) and `fleet_server_cap` (retry at the next local day). The fleet checks in this order: suppressed, held, server_paused, server_cap.
- **`fleetclient.Claim`** gains `ServerIPv4`, `Day` and `MessageID`, set for a confirmed own_server first contact. The fleet's server ramp uses the same constants as `safety`, from `MIN(day)` in `server_sends`.
- **Pausing and resuming:** `fleetclient.ServerPause{Slot, ServerIPv4, Reason}`; `Client.PauseServer` and `ResumeServer` call `POST /api/v1/server-pauses` and `POST /api/v1/server-resumes` (both answer 204). A pause while one is open is a no-op, and any slot may resume. Fleet events: `server.paused` and `server.resumed`.
- **Reporting:** a bot reports through `SyncFleet` (at start and every 5 minutes), walking actions after `fleet_claim_cursor`. A `mailbox.paused` for `server_refused` or `blocklisted` becomes `PauseServer`; resuming such a mailbox becomes `ResumeServer`. Other bots may be held up to 5 minutes later; that fails safe.

### 13.5 Invariants added

16. **A paused mailbox sends nothing** until the owner resumes it.
17. **Replies always wait for the owner**, whatever a campaign's trust level.
18. **A trusted draft goes out only after all three checks pass**, and spot checks continue for as long as a campaign is trusted.

## 14. R4: any niche, with a strategy

PRD-v2 §7 and §8. Instance-side names unless a line says "fleet". A bot with no brief behaves exactly as R3: version 1's prompts, the site check, and no strategy.

### 14.1 Packages and tables

New packages, in architecture §3's order:
- **`evidence`** (after `sitecheck`, before `scoring`): quotes from a lead's own site, their store, and the job that gathers them.
- **`sources/web`** (after `evidence`): leads from pages the approved strategy names (no web search in R4).
- **`sources/overture`** (after `sources/osm`): leads from the Overture Maps places dataset, read from its public Parquet files with no account (CO-083). New dependency `github.com/parquet-go/parquet-go` (Apache-2.0, pure Go), approved here.
- **`strategy`** (after `campaign`): the bot's strategy, its versions, and applying the approved one to campaigns.
- **fleet `fleet/search`**: not built in R4 (see §14.5).

Instance migration `0003_strategy_evidence.sql`, the only R4 migration. R4 needs no fleet migration.

| Table | Columns |
|---|---|
| `strategies` | `id`, `version` UNIQUE, `status` (`writing`, `proposed`, `approved`, `superseded`, `discarded`, `failed`), `origin` (`bot`, `owner`, `dictated`), `based_on` NULL, `dictated_text`, `sections_json`, `missing_json`, `fail_reason`, `created_at`, `decided_at` NULL. A partial unique index allows only one `approved` row. |
| `evidence` | `id`, `lead_id` FK, `quote`, `page_url`, `bears_on` (`what`, `who`, `need`), `found_at`. UNIQUE (`lead_id`, `page_url`, `quote`). Append-only, enforced by triggers. |

- **New column** `campaigns.strategy_id` NULL: the strategy version that last applied the campaign.
- **`campaigns.source` gains `web`.** The column is free text, so no constraint changes; `campaign.validate` accepts it.

**Settings:**

| Key | Type | Default |
|---|---|---|
| `bot_brief` | string: the brief, in the owner's words | empty |
| `bot_start_hint` | string: the starting point's one line for the strategist. Set only by the fleet's configure call. | empty |

- The fleet's `bots.brief` is the brief as written when the bot was created. From then on the bot's `bot_brief` is the one in use, and only the bot's Brief screen changes it.
- **No `crawl4ai` container.** Pages are read in Go through sitecheck's safe client (`sitecheck.Read`). The owner confirmed this on 2026-12-01 after CO-069, and PRD-v2 §8, §12 and §15 now say so.

### 14.2 Exported names

```go
// fleetclient (CO-071)
// Configure gains Brief, StartHint string.
// Summary gains Strategy struct{ Approved bool; Waiting int } // Waiting: proposed versions the owner hasn't decided
type SearchRequest struct{ Slot int; Query, Country string }
type SearchHit struct{ URL, Title, Snippet string }
type SearchResult struct{ Hits []SearchHit }
var ErrRateLimited error // 429: the fleet's one search pace isn't due yet
func (c *Client) Search(ctx, r SearchRequest) (SearchResult, error) // POST /api/v1/search. 401 is ErrUnauthorized,
                                                                    // 429 ErrRateLimited, any 5xx (503 too) ErrUnreachable

// settings (CO-071)
func (s *Store) BotBrief(ctx) (string, error)
func (s *Store) SetBotBrief(ctx, brief string) error
func (s *Store) BotStartHint(ctx) (string, error)

// fleet/start: Point.Hint string, one line for the strategist (CO-071)
// fleet/app:   CreateBot(ctx, name, goal, brief, hint string, identity, budgetMicros, countries); hint follows brief (CO-071)
// app:         fleetClient() (*fleetclient.Client, error) // nil, nil when standalone; fleetOptions builds on it (CO-071)

// sources/osm (CO-084): Area gains BBox [4]float64 `json:"bbox,omitempty"` // west, south, east, north, from Nominatim
// strategy (CO-084):    Where gains OvertureCategories []string // Overture basic_category labels
// campaign (CO-084):    SourceConfig gains OvertureCategories []string `json:"overture_categories"`
// app (CO-084):         Options gains OvertureCatalogURL string // "": overture.CatalogURL

// sources/overture (CO-083)
const CatalogURL = "https://stac.overturemaps.org/catalog.json"
type Place struct{ ID, Name, Category, Website, Locality, Country string; Confidence float64 }
var ErrSchemaChanged error // the newest release lacks a column read here, or changed its type
func Categories() []string  // Overture's basic_category labels, embedded
func IsCategory(s string) bool
func NewReader(hc *http.Client, catalogURL string) *Reader
func (r *Reader) Places(ctx, bbox [4]float64, categories []string) ([]Place, error) // open, with a website, highest confidence first
func New(rd *Reader, ld *leads.Service, q *jobs.Queue, c clock.Clock) *Source
func (s *Source) HandleFetch(ctx, payload json.RawMessage) error // source.overture.fetch

// campaign (CO-070)
// Campaign gains StrategyID int64 (0 is NULL).
type SourceConfig struct {
	Areas      []osm.Area `json:"areas"`
	Categories []string   `json:"categories"`
	Phrases    []string   `json:"phrases"`
	Pages      []string   `json:"pages"`
	Evidence   string     `json:"evidence"` // EvidenceSiteCheck or EvidenceQuotes
	Fit        string     `json:"fit"`      // what makes a lead a fit, from the strategy
}
const EvidenceSiteCheck = "site_check"
const EvidenceQuotes = "quotes"
// An osm config without "evidence" means site_check: decoding one gives EvidenceSiteCheck.

// sitecheck (CO-073)
type Page struct{ FinalURL string; Status int; Text string; Links, Emails []string }
func (c *Checker) Read(ctx, rawURL string) (Page, error)

// evidence (the store: CO-070; the gatherer: CO-075)
type Quote struct{ ID, LeadID int64; Quote, PageURL, BearsOn string; FoundAt time.Time }
func Add(ctx, tx *sql.Tx, q Quote) error                   // a repeat of (lead, page, quote) is a no-op
func ForLead(ctx, db *sql.DB, leadID int64) ([]Quote, error) // oldest first
func NewGatherer(db *sql.DB, ck *sitecheck.Checker, model llm.Client, ld *leads.Service, q *jobs.Queue, l *actionlog.Log, c clock.Clock) *Gatherer
func (g *Gatherer) HandleGather(ctx, payload json.RawMessage) error // lead.evidence

// sources/web (CO-079). No web search in R4 (CO-069): no Searcher, no HandleSearch, no source.web.search.
func New(ld *leads.Service, ck *sitecheck.Checker, model llm.Client, q *jobs.Queue, l *actionlog.Log, c clock.Clock) *Source
func (s *Source) HandleRead(ctx, payload json.RawMessage) error   // source.web.read

// strategy (CO-074)
type Section struct {
	Channel, Who      string // Channel is "email" in R4
	Where             Where
	Evidence          string          // campaign.EvidenceSiteCheck or campaign.EvidenceQuotes
	Fit               string          // the evidence to look for on the lead's own site
	Angles            []string        // one or two; each becomes a variant
	Steps             []campaign.Step // one to three
	DailyVolume       int             // 1 to 50
	StopWhen, Success string
}
type Where struct {
	Places                     []osm.Area // OSMAreaID is 0 until strategy.apply resolves it
	Categories, Phrases, Pages []string
}
type Version struct {
	ID           int64
	Version      int
	Status       string // the strategies.status values
	Origin       string // "bot", "owner" or "dictated"
	BasedOn      int64  // 0 is NULL
	DictatedText string
	Sections     []Section
	Missing      []string // what the bot needed and didn't have
	FailReason   string
	CreatedAt    time.Time
	DecidedAt    time.Time // zero until approved, superseded or discarded
}
type AreaResolver interface {
	ResolveArea(ctx, name, country string) (osm.Area, error)
} // *osm.Source satisfies it; its one-a-second refusal wraps osm.ErrRateLimited (internal/sources/osm/area.go)
func WithWebSearch() Option // the bot can search the web: proposals may use search phrases. Never set in R4 (no web search, CO-069).
func New(db *sql.DB, st *settings.Store, model llm.Client, cs *campaign.Service, areas AreaResolver, q *jobs.Queue, l *actionlog.Log, c clock.Clock, opts ...Option) *Service
// Reading
func (s *Service) Approved(ctx) (Version, bool, error)
func (s *Service) Latest(ctx) (Version, bool, error) // the highest version number
func (s *Service) Get(ctx, id int64) (Version, error)
func (s *Service) List(ctx) ([]Version, error) // newest first
// Changing
func (s *Service) Propose(ctx) (int64, error)                                 // a writing version, origin bot, and strategy.write
func (s *Service) Dictate(ctx, text string) (int64, error)                    // the same, origin dictated
func (s *Service) Edit(ctx, basedOn int64, sections []Section) (int64, error) // a proposed version, origin owner
func (s *Service) Approve(ctx, id int64) error                                // proposed to approved; the old approved to superseded
func (s *Service) Discard(ctx, id int64) error                                // proposed to discarded
func (s *Service) Validate(ctx, sections []Section) ([]string, error)         // problems in plain words; none means valid
// Jobs
func (s *Service) HandleWrite(ctx, payload json.RawMessage) error // strategy.write
func (s *Service) HandleApply(ctx, payload json.RawMessage) error // strategy.apply

// fleet/search (CO-078)
func New(baseURL string, engines []string, hc *http.Client, c clock.Clock) *Client
func (c *Client) Search(ctx, r fleetclient.SearchRequest) (fleetclient.SearchResult, error)
// fleetclient.ErrRateLimited before the fleet's pace is due; fleetclient.ErrUnreachable when SearXNG doesn't answer.

// fleet/api (CO-078): New(st, tokens, opts ...Option); WithSearch(c *search.Client) Option.
// Without WithSearch, POST /api/v1/search answers 503.

// web (instance): Deps.Strategy *strategy.Service (CO-080)
```

### 14.3 Jobs, actions and the model

**Job kinds:**
- `strategy.write {strategy_id}`: proposes (origin `bot`) or files dictated text into sections (origin `dictated`).
- `strategy.apply {strategy_id, next_place}`: resolves places, then calls `campaign.Save`. On `errors.Is(err, osm.ErrRateLimited)` it requeues itself a second later with `next_place`, the index of the place to resume from (omitted, so 0, when Approve queues it), so a place Nominatim doesn't find is never looked up twice. Any other error is returned and the queue backs off.
- `lead.evidence {lead_id, fit}`
- `source.web.search`: not built in R4 (no web search, CO-069).
- `source.web.read {campaign_id, url, as: site|listing, fit}`
- `source.overture.fetch {campaign_id, bbox, categories, evidence, fit}`: one per area of a campaign with Overture categories (CO-083, CO-084). At most 200 new leads per fetch, highest confidence first; never an identity.
- `source.osm.fetch` gains `evidence` and `fit`, so a map-data campaign that gathers quotes sends its leads to `lead.evidence` instead of `sitecheck.run`.

**Action types:** `strategy.proposed`, `strategy.edited`, `strategy.approved`, `strategy.discarded`, `strategy.failed`, `strategy.applied`; `evidence.gathered`; `source.searched`; `source.page_read`.
- **Detail holds counts only:** never a quote, a page address, a search phrase, the brief or dictated text. A `strategy.*` row names its version by `strategy_id` and `version`.

**Model:** a new task `plan`, mapped to the strong model. The first run sets it to the writing model.

| Prompt | Version | Task | Used |
|---|---|---|---|
| `strategy.propose` | 1, then 2 (CO-084: lists Overture categories) | `plan` | `strategy.write`, origin `bot` |
| `strategy.file` | 1, then 2 (CO-084) | `plan` | `strategy.write`, origin `dictated` |
| `evidence.quotes` | 1 | `extract` | `lead.evidence` |
| `source.page` | 1 | `extract` | `source.web.read` |
| `score.fit` | 2 | `score` | with a brief; version 1 without |
| `draft.sequence` | 2 | `draft` | with a brief; version 1 without |
| `draft.fact_check` | 2 | `review` | with a brief; version 1 without |

### 14.4 Routes and screens

| Route (instance) | Screen | Design file |
|---|---|---|
| `GET /brief`, `POST /brief` | The brief | `brief.html` |
| `GET /strategy` | The proposed version beside the approved one | `strategy.html` |
| `GET /strategy/{id}` | One version, and its edit form | `strategy-edit.html` |
| `POST /strategy/propose` | Ask the bot for a proposal | button on Strategy |
| `POST /strategy/dictate` | File the owner's own words into sections | the box on Strategy |
| `POST /strategy/{id}/edit`, `POST /strategy/{id}/approve`, `POST /strategy/{id}/discard` | Owner decisions | buttons on the two screens above |

- **Lead detail** gains the evidence: each quote, what it bears on, and a link to its page (`lead.html`).
- **The fleet screen** shows "Planning" for a bot without an approved strategy and "Strategy to approve" in Needs you (`fleet.html`). The first run ends on the bot's Strategy screen (`fleet-welcome.html`).

### 14.5 The search service (fleet)

**Not built in R4** (owner's default, 2026-12-01). CO-069 found no free search engine that allows automated use and yields leads, so CO-078 was dropped. This section stays as the design if the owner later accepts a keyed search API; the names CO-071 added (`fleetclient.Search`, `SearchRequest`, `SearchResult`) stay unused until then.

| Service | Image | Volume | Label `outreach.role` |
|---|---|---|---|
| `searxng` | SearXNG, pinned by tag; `container_name: searxng` | none | `service` |

- **No published port.** A new network `search-net` joins `searxng` and `fleet` only.
- **Settings** from `deploy/searxng/settings.yml`, mounted read-only: JSON output on, image proxy and favicons off, limiter off, engines limited to the allowlist (CO-069).
- **`.env` key `OUTREACH_SEARCH_SECRET`,** 32 random bytes in hex, which `install.sh` adds once. Compose gives it to SearXNG as its secret key.
- **The fleet reads `OUTREACH_SEARCH_URL`** (for example `http://searxng:8080`). Unset, search isn't set up and `/api/v1/search` answers 503.
- **Fleet internal API `POST /api/v1/search`:** body `SearchRequest`, answer `SearchResult`. It takes the bot's own token, and `Slot` must be that token's (403 otherwise, as for `check`). It answers 429 when the fleet's pace isn't due, and 503 when search isn't set up or SearXNG doesn't answer.
- **Bots never reach searxng.** They call `POST /api/v1/search` on the fleet with their own token, and the fleet keeps one pace for all bots.

### 14.6 Rules

- **Overture reads only what its catalog names.** It reads `latest` from the official STAC catalog, never a pinned release (releases are kept 60 days), and follows a file URL only on `https://overturemaps-us-west-2.s3.us-west-2.amazonaws.com` or the catalog's own host. It reads only row groups that overlap the area. A missing or retyped column is `ErrSchemaChanged`, never a guess.

- **Nothing runs until approved.** Only `Approve`, from an owner POST, sets `approved`. Within `strategy`, only `HandleApply` creates or changes campaigns, and it does nothing unless its version is still the approved one.
- **A version is made only by the owner:** `Propose`, `Dictate` and `Edit`, each from an owner POST. A strategy needs a brief: `Propose` and `Dictate` refuse while `bot_brief` is empty.
- **Proposals.** The bot proposes only from the brief, identity, goal, starting-point hint, and the countries whose email rule isn't off. What it lacked goes to `missing_json`. Dictated text is filed only from what it states.
- **Code validates a proposal, with one retry:**
  - phrases ≤10, pages ≤20 (http or https), map categories `key=value`, 1–3 steps, daily volume 1–50;
  - also: one section, for `email`; one or two angles; `evidence` is `site_check` or `quotes`, and `site_check` only with places; at least one of places with categories, phrases or pages; places only in countries whose email rule isn't off; phrases only with `WithWebSearch`.
  - A second invalid reply, or any model error, makes the version `failed` with a plain `fail_reason`. An owner's `Edit` that fails validation is refused and creates nothing.
- **The bot never changes its own strategy.** Suggestions arrive in R7.
- **Approving** supersedes the previous approved version in the same transaction, and queues `strategy.apply`.
- **Applying.** One campaign per approved strategy, updated in place by later versions:
  - places are resolved one at a time; when the place search refuses for its pace, apply queues itself again a second later. A resolved `OSMAreaID` is written back into `sections_json`, the only change ever made to an approved version. A place not found is left out and counted.
  - source `web` when the section has phrases or pages, else `osm`; segment `A`; countries from the places, or with no places every country whose email rule isn't off; daily cap from `DailyVolume`; minimum score `scoring.QualifiedThreshold`; one variant per angle; `StrategyID` set.
  - a new campaign is saved `active`; an existing one keeps its status. Apply then queues `campaign.source`.
- **New versions.** Sequences already approved finish as approved; new leads use the new version; a campaign whose angle or sequence changes returns to review all (`campaign.Save` already does this).
- **Evidence.**
  - A quote is kept only if it appears word for word on the page it was read from, and that page is on the lead's own site. At most 5 per lead.
  - Emails come only from `Page.Emails` of pages on the lead's own site; listing-page addresses are dropped.
  - Page text goes to the model for one call and is never stored or logged; only kept quotes are stored.
  - Leads found on the web always gather quotes. `evidence` chooses only for map-data leads.
- **Usage policy.** robots.txt on every read; a page is read as a listing only if the approved strategy names it; shared platforms and directories are never fetched; search goes only to allowlisted engines.
- **Country.** A web lead's country is taken only from an address on its own pages. A lead without one is never enrolled.
- **Guardrails** are unchanged, and a strategy cannot turn a country on.
- **Standalone and version 1.** No web search; with no brief, the version 1 prompts are used.

### 14.7 Invariants added

19. **Only the owner approves a strategy.** Nothing a strategy describes runs until the owner approves that version, and the bot never changes its own strategy.
20. **Evidence is quoted from the page, never written by the model.** A quote is stored only when it appears word for word on the lead's own page it names.
21. **Only the fleet calls the search service** (no search service in R4). Bots ask the fleet with their own token; the fleet keeps one pace for all bots and asks only allowlisted engines.

**Version 1 rule widened.** Invariant 5 (only stated facts) also covers the brief's "proof" (PRD-v2 §6.1): drafts may state facts only from the identity, the brief, and stored observations about the lead (site-check findings and evidence quotes).

## 15. R5: social publishing

PRD-v2 §11.1 and §16. Instance-side names unless a line says "fleet". A bot publishes short posts to social networks through **Postiz**, an open-source publisher (AGPL-3.0) that runs as an optional, unmodified service on the owner's machine. A post is a broadcast: it has no lead, no recipient and no conversation. A bot with no `OUTREACH_POSTIZ_API`, and an installation with publishing off, behave exactly as before R5.

Facts about Postiz below were read from its documentation and repository on 2026-11-17 and are confirmed again, with sources and dates, by CO-094 before any task relies on them. Where CO-094 finds a difference, CO-094 asks and this section is corrected first.

### 15.1 Containers, networks and settings

- **Publishing services** (fleet side, Compose profile `publishing`): `postiz` and the services it needs, today PostgreSQL, Redis and the Temporal workflow engine with its own database (and Elasticsearch, unless CO-094 confirms Temporal runs without it). Each carries the labels `outreach.role: service` and `outreach.group: publishing`, a fixed `container_name`, and a memory limit from CO-094's measurements.
  - `install.sh` **creates them and never starts them**. The fleet starts and stops them (§15.6). A re-run of the install line neither starts nor stops them and keeps their data.
  - **No publishing service publishes a port.** Only the fleet does (invariant 13).
- **Networks:** `publish-net` joins `fleet` and `postiz`; `postiz-net` joins `postiz` and its own services, and is the one that reaches the internet; `postiz` also joins each `bot-N-net`, so a bot reaches Postiz's public API by its container name. Bots still share no network with each other.
- **Volume `publishing-config`:** mounted read-write in `fleet` at `OUTREACH_PUBLISHING_DIR` and read-only in `postiz` at `/config`. It holds `postiz.env`, the network settings the fleet writes (§15.6); `postiz` reads it at start, before the image's own entrypoint.
- **Port `127.0.0.1:7809`**, published on the fleet's one listener: the publisher's own screens (Postiz's interface), passed on by the fleet (§15.6).

| Variable | Used by | Meaning | Default |
|---|---|---|---|
| `OUTREACH_POSTIZ_API` | instance | Postiz's public API as a bot reaches it: `http://postiz:5000/api/public/v1` in Compose | unset: this bot does not publish |
| `OUTREACH_POSTIZ_UI` | fleet | Postiz's interface as the fleet reaches it, for port 7809: `http://postiz:5000` | unset: publishing is not installed |
| `OUTREACH_PUBLISHING_DIR` | fleet | Where the fleet writes `postiz.env` | `/publishing` |
| `POSTIZ_JWT_SECRET`, `POSTIZ_DB_PASSWORD`, `TEMPORAL_DB_PASSWORD` | Compose, from `.env` | Postiz's own secrets, 32 random bytes in hex, written by `install.sh` when missing | none |

Postiz's own environment in Compose: `FRONTEND_URL` and `MAIN_URL` `http://localhost:7809`, `NEXT_PUBLIC_BACKEND_URL` `http://localhost:7809/api` (its own host name, CO-108: see R5-7), `DISABLE_REGISTRATION` `false` (one sign-up per bot workspace; see below), `NOT_SECURED` `true` (so sign-in cookies work over plain http on 127.0.0.1), `BACKEND_INTERNAL_URL` `http://localhost:3000`, `TEMPORAL_ADDRESS` `temporal:7233`, `IS_GENERAL` `true`, local storage for uploads. Postiz publishes no port, and 7809 sits behind the owner key (§15.6), so open registration reaches only the owner. The network settings (`MASTODON_URL`, `MASTODON_CLIENT_ID`, `MASTODON_CLIENT_SECRET`, `LINKEDIN_CLIENT_ID`, `LINKEDIN_CLIENT_SECRET`) come only from `/config/postiz.env`.

**One Postiz sign-up, one workspace per bot** (CO-094 against Postiz v2.26.0, 2026-12-01). Postiz creates a workspace only at sign-up, so the owner registers once per bot (for example `you+bot1@example.com`; no email is sent while `RESEND_API_KEY` is unset), and may invite their first login to each workspace (Settings → Teams) to switch between them. One workspace with several "customers" shares one key and would break R5-6. Each bot gets its own Postiz workspace (an "organization" in Postiz's data model, which holds the connected accounts and the public API key). The owner connects that bot's network accounts in its workspace, then gives the workspace's API key to that bot's Connections screen. A bot's key opens only its own workspace.

### 15.2 Packages and tables

New packages:
- **`channel/postiz`** (after `channel/email`): Postiz's public API as one `channel.Publisher` per network, plus `channel/postiz/postiztest`, an in-process fake Postiz.
- **`posts`** (after `inbox`, before `web`): weekly batches, the rules a post must pass, the owner's decisions, the hand-off runner and the outcome check.
- **`fleet/publish`** (fleet, after `fleet/docker`): turning publishing on and off, the network settings file, and registering the app on the owner's Mastodon server.

Instance migration `NNNN_social_publishing.sql`, **the only R5 instance migration**. `NNNN` is the next free number once R4 has merged (`0003` if R4 added none). R5 adds no fleet migration.

| Table | Columns |
|---|---|
| `posts` | `id`, `week_of` (the local date of that week's Monday, `YYYY-MM-DD`), `body`, `original_body` NULL, `status` (`draft`, `approved`, `rejected`, `cancelled`), `scheduled_at`, `missing_json`, `prompt_id`, `prompt_version`, `model`, `created_at`, `decided_at` NULL. Indexes on `week_of` and `(status, scheduled_at)`. |
| `post_targets` | `id`, `post_id` FK, `network`, `status` (`waiting`, `handed_over`, `published`, `failed`, `cancelled`), `external_id`, `url`, `error`, `published_at` NULL, `updated_at`. UNIQUE `(post_id, network)`. |

- **`send_ledger` is rebuilt** in the same migration: `message_id` becomes NULL-able (still UNIQUE), and it gains `post_target_id` NULL UNIQUE, referencing `post_targets`, with a CHECK that exactly one of the two is set. Every existing row and column, `mailbox_id` included, is kept, and the index `(mailbox_id, intent_at)` is recreated.
- **Network names** join architecture §6.2: `bluesky` and `mastodon`, beside `linkedin`. The action is `post`, already listed there.

### 15.3 Exported names

```go
// channel
type Post struct{ PostTargetID int64; Body string }
type PostOutcome struct{ Status /* "pending"|"published"|"failed" */, URL, Error string; At time.Time }
type Publisher interface {
    Channel                                                   // Name() is the network: "bluesky", "mastodon", "linkedin"
    Publish(ctx, p Post) (externalID string, err error)       // wraps ErrNotSent when the publisher definitely refused it
    Outcome(ctx, externalID string) (PostOutcome, error)
}

// channel/postiz
type Account struct{ ID, Network, Name string; Disabled bool } // Postiz's public API has no "needs reconnecting" field (CO-092)
func New(baseURL string, sec *secrets.Store, network string, hc *http.Client, c clock.Clock) *Channel // key: secrets "postiz_key"; c bounds Outcome's window
func Accounts(ctx, baseURL, key string, hc *http.Client) ([]Account, error)          // the key's workspace only; for the Connections test
func KeptAccounts(ctx, baseURL string, sec *secrets.Store, hc *http.Client) ([]Account, error) // the same with the kept postiz_key, read here so web never holds it (CO-098)
func (c *Channel) Name() string; Health(ctx) channel.Health; Publish(ctx, p channel.Post) (string, error); Outcome(ctx, externalID string) (channel.PostOutcome, error)
// channel/postiz/postiztest
func New(t *testing.T) *Server // workspaces by key, accounts per network, recorded posts; never contacts a network
// (the fake's controls, such as failing, timing out, disconnecting an account and setting an outcome, are CO-092's to name)

// secrets: Name gains "postiz_key" (CO-098 sets it; channel/postiz reads it)

// settings
func SocialNetworks() []string                          // "bluesky", "mastodon", "linkedin": the networks R5 publishes to
func (s *Store) PublishNetworks(ctx) ([]string, error)  // this bot's networks
func (s *Store) SetPublishNetworks(ctx, ns []string) error // an unknown network is refused
func (s *Store) PostsPerWeek(ctx) (int, error)
func (s *Store) SetPostsPerWeek(ctx, n int) error       // 0 to 14
// CapFor: a "<network>/post" pair missing from caps reads as that network's default post cap (§15.4)

// config: Config gains PostizAPI string, from OUTREACH_POSTIZ_API

// actionlog: the post.* action types in §15.4

// fleetclient: Summary.Today.Posts int (post targets handed over today); Summary.NeedsYou.Posts int (drafts waiting)

// safety
// Send gains PostTargetID int64: with Action "post", the post target going out; LeadID, MessageID and MailboxID are 0,
// Channel is the network and To is the network's name. LedgerEntry gains PostTargetID int64 (MessageID is 0 for a post).

// posts
type Post struct{ ID int64; WeekOf, Body, OriginalBody, Status string; ScheduledAt time.Time; Networks, Missing []string; PromptID string; PromptVersion int; Model string; CreatedAt, DecidedAt time.Time }
type Target struct{ ID, PostID int64; Network, Status, ExternalID, URL, Error string; PublishedAt, UpdatedAt time.Time }
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service
func Validate(body string, networks []string, p settings.OwnerProfile) []string // problems; empty means acceptable
func Limit(network string) int                                                 // characters: bluesky 300, mastodon 500, linkedin 3000
func (s *Service) WeekOf(ctx, t time.Time) (string, error)                      // in the working-hours zone
func (s *Service) InsertDrafts(ctx, weekOf string, ps []Post) error             // posts and one waiting target per network, one transaction
func (s *Service) Get(ctx, id int64) (Post, []Target, error)
func (s *Service) Week(ctx, weekOf string) ([]Post, error)
func (s *Service) Pending(ctx) ([]Post, error)                                  // drafts waiting for the owner, oldest week first
func (s *Service) Approve(ctx, id int64) error
func (s *Service) ApproveWeek(ctx, weekOf string) (approved int, err error)
func (s *Service) Edit(ctx, id int64, body string) error
func (s *Service) Reject(ctx, id int64, reason string) error
func (s *Service) Cancel(ctx, id int64) error
func (s *Service) Due(ctx) ([]Target, error)          // waiting targets of approved posts at or past their time, in their week
func (s *Service) Outstanding(ctx) ([]Target, error)  // handed over, outcome not yet known
func (s *Service) MarkHandedOver(ctx, targetID int64, externalID string) error
func (s *Service) MarkPublished(ctx, targetID int64, url string, at time.Time) error
func (s *Service) MarkFailed(ctx, targetID int64, reason string) error
func (s *Service) Requeue(ctx, targetID int64) error   // the owner found an unresolved hand-off did not go out
func (s *Service) ExpireWeeks(ctx) (int, error)        // cancels what belongs to a week that has ended
func NewPlanner(s *Service, m llm.Client, st *settings.Store, n *notify.Notifier, l *actionlog.Log, c clock.Clock) *Planner
func (p *Planner) Plan(ctx) error                      // posts.plan
func NewRunner(s *Service, g *safety.Guard, pubs map[string]channel.Publisher, st *settings.Store, l *actionlog.Log, c clock.Clock) *Runner
func (r *Runner) Tick(ctx) error                       // posts.tick
func NewChecker(s *Service, g *safety.Guard, pubs map[string]channel.Publisher, st *settings.Store, n *notify.Notifier, c clock.Clock) *Checker
func (k *Checker) Check(ctx) error                     // posts.check

// app (wire.go): publishers map[string]channel.Publisher, one postiz.Channel per settings.SocialNetworks(),
// built only when config.PostizAPI is set (CO-098). web.Deps gains PostizAPI string, Publishers map[string]channel.Publisher
// (CO-098) and Posts *posts.Service (CO-095).

// fleet/publish (fleet)
type Docker interface{ List(ctx) ([]docker.Container, error); Start(ctx, name string) error; Stop(ctx, name string) error; Restart(ctx, name string) error }
type Network struct{ Name /* "mastodon"|"linkedin" */, Server /* mastodon: https://… */, ClientID, ClientSecret string }
type NetworkState struct{ Name, Server string; Set bool; SetAt time.Time } // never a client id or secret
type State struct{ Installed, On bool; Containers []docker.Container; Networks []NetworkState }
func New(d Docker, dir, uiURL string, hc *http.Client, st *fleet.Store, c clock.Clock) *Service
func (s *Service) State(ctx) (State, error)
func (s *Service) On(ctx) error   // starts every outreach.group=publishing container: data stores, then the workflow engine, then Postiz
func (s *Service) Off(ctx) error  // stops them in the reverse order
func (s *Service) SetNetwork(ctx, n Network) error // Mastodon with no client id registers an app on n.Server; writes postiz.env; restarts Postiz when on
func (s *Service) UIURL() string
// fleet/app: Config gains PostizUI, PublishingDir, PostizPublicURL (R8, CO-174: OUTREACH_POSTIZ_PUBLIC_URL, the Mastodon callback's origin); func (a *App) Publisher() *publish.Service
// fleet/web: App gains Publisher() *publish.Service
```

### 15.4 Jobs, actions and settings

- **Job kinds:**
  - `posts.plan`, none, every 24 h: expires ended weeks, then drafts the current week when it has no posts and at least two working days are left, and the coming week from three days before it starts.
  - `posts.tick`, none, every 5 min: hands each due target to its network through the guard.
  - `posts.check`, none, every 15 min: reads the outcome of handed-over targets and each network's account state.
- **Action types:** `post.drafted`, `post.approved`, `post.edited`, `post.rejected`, `post.cancelled`, `post.published`, `post.failed`. The guard records `send.blocked`, `send.attempted`, `send.succeeded` and `send.failed` for posts, with the network as `Channel`, action `post` and `post_target_id` in `Detail`.
- **Fleet event kinds:** `publishing.started`, `publishing.stopped`, `publishing.network_set` (the network's name only).
- **Block reasons:** none new. A post can be refused with `paused`, `channel_stopped`, `cap_reached` or `outside_hours`.
- **Channel stop reasons:** `reconnect_needed` (Postiz shows the account disabled; the owner signs it in again on Postiz. Its public API doesn't report a needed sign-in, which shows up as a failed post instead), `publish_refused` (Postiz refused a hand-off), `publish_failed` (Postiz reports a post failed on the network).
- **Settings:**

| Key | Type | Default |
|---|---|---|
| `publish_networks` | `[]string`, each from `settings.SocialNetworks()` | empty: the bot publishes nothing |
| `posts_per_week` | int, 0 to 14 | `3` **(proposal)** |
| `caps` | unchanged; a `<network>/post` pair missing from it reads as `bluesky/post` 2, `mastodon/post` 2, `linkedin/post` 1 per day **(proposal)** | unchanged |

### 15.5 Rules

- **A post goes to every network of the bot.** At planning, each post gets one `waiting` target per network in `publish_networks`. Its body must fit the shortest `Limit` among them.
- **What a post may say** (`posts.Validate`):
  - plain text within each network's limit;
  - no mention of anyone (no `@handle`, `@user@server` or tag of an account);
  - no placeholder and no markup;
  - a link only if it is the identity's booking link or a portfolio link.
  - Facts come only from the bot's identity (invariant 5); the planner lists what it needed and did not have in `missing_json`.
- **Planning:** one model call per batch, task `draft`, prompt `post_batch` version 1, with the identity, the bot's name and goal, the networks and their limits, and the number of posts. Posts are spread over the week's working days, each at the middle of the working day in the owner's zone **(proposal)**. A malformed reply inserts nothing: the job retries, then raises a `needs_review` alert.
- **Decisions:**
  - `Approve` refuses a post with a problem or a missing fact; an edit clears missing facts.
  - `ApproveWeek` approves every draft of the week that has neither, and leaves the rest waiting.
  - `Edit` keeps the first `original_body` and returns an approved post to `draft`. A post with any target already handed over cannot be edited, rejected or cancelled.
  - `Reject` and `Cancel` set every waiting target to `cancelled`.
- **Weeks end.** Nothing is published after its week: `ExpireWeeks` cancels the drafts and waiting targets of a week that has ended (`post.cancelled`).
- **The hand-off** (`posts.tick`), oldest due target first, at most one per network per tick:
  1. `Validate` again; a post that now fails is cancelled, never handed over;
  2. `Authorize` (channel = network, action `post`);
  3. `Begin`;
  4. `Publisher.Publish`, of type "now";
  5. `Confirm` and `MarkHandedOver`; or, on `ErrNotSent`, `Fail`, `MarkFailed` and the network stops (`publish_refused`); or, on any other error, nothing: the ledger row stays open, is shown to the owner on Channels, and is never retried.
- **The guard for a post:**
  - checks the pause, the network's channel state, the network's `post` cap today, and working hours;
  - has no lead, so the do-not-contact, fleet, country, ramp, mailbox and server checks do not apply. A post reaches no person, so it does not ask the fleet; invariant 9 governs messages to people;
  - `Begin` re-checks the cap and the 90-second gap in its transaction, keyed by `post_target_id`;
  - `Confirm` and `Fail` record the outcome and the network's last success, with no ramp, no claim and no mailbox.
- **Outcomes** (`posts.check`): `published` stores the link (http or https only) and records `post.published`. `failed` records `post.failed` and stops the network (`publish_failed`). `pending` after 24 hours is treated as failed. A network whose account Postiz marks disabled stops (`reconnect_needed`) with one `channel_stopped` alert. Only the owner's Resume on Channels starts a network again.
- **Unresolved hand-offs** appear on Channels beside unresolved emails. "It went out" is `Confirm` plus `MarkHandedOver`; "It did not" is `Fail` plus `Requeue`.
- **Approval, trust and auto-mode never touch posts.** `approval_items`, campaign trust and `auto_mode` are for email; posts have their own decisions above.
- **Postiz's public API** (checked against its source on 2026-12-01, CO-092):
  - There is no read of one post. `Outcome` lists posts from now minus 48 hours to now plus 1 hour and finds the id; a missing id is `pending`.
  - The create-post limit (`API_LIMIT`, 90 an hour by default, answered with 429) counts per organization, so per bot workspace.
- **Postiz's public API** is reached only at `OUTREACH_POSTIZ_API`, with the bot's `postiz_key` in the `Authorization` header. Calls are bounded in time and size and follow no redirects. Its answers are untrusted text: escaped on screen, never `template.HTML`. Its create-post rate limit is per installation; at the caps above five bots stay well under it.

### 15.6 Fleet: turning publishing on, network setup, and the publisher's port

- **Screens** (fleet): `GET /publishing`, `POST /publishing/on`, `POST /publishing/off`, `POST /publishing/networks/{network}` (design file `fleet-publishing.html`).
- **On and off.** `On` starts the publishing containers through the Docker proxy, in order; `Off` stops them. Their state, memory and CPU appear with the other shared services on the Containers card.
- **Network setup.** Bluesky needs nothing here: the owner signs in to it inside Postiz with an app password.
  - **Mastodon:** the owner types the server address (https, a public host). The fleet registers an app there with Postiz's callback on `http://localhost:7809` (CO-108) and the scopes CO-094 confirms, then writes the three `MASTODON_*` values.
  - **LinkedIn:** the owner pastes the client ID and secret of their own LinkedIn developer app.
  - `postiz.env` is written atomically, keeps the other network's lines, and is readable only by Postiz. The fleet then restarts Postiz when it is on.
  - Client IDs and secrets are write-only: never in `fleet.db`, an event, a page, a log or an error.
- **Port 7809.** The fleet answers it like every other port, behind `web.Gate` with the fleet's key and the bot-address refusal, and passes requests to `OUTREACH_POSTIZ_UI`.
  - It removes the `outreach_owner` cookie from every request it passes on, and keeps Postiz's own cookies.
  - With publishing off, or Postiz not answering, it shows "Publishing is off. Turn it on from the fleet."
  - A network's sign-in callback arrives as a cross-site redirect, which the `SameSite=Strict` owner cookie does not follow. **The one exemption from `web.Gate`** (PM, 2026-12-01, CO-104's `ask`):
    - **When it applies:** only a `GET` to exactly `/integrations/social/mastodon` or `/integrations/social/linkedin`, only on port 7809, and only with `Sec-Fetch-Site: cross-site`. It still sits behind the bot-address refusal and the loopback Host check.
    - **What it serves:** a fixed fleet page with no Postiz content and no cookie. The page reloads the same path and query, as a relative URL escaped by `html/template` (a meta refresh plus a Continue link). Headers: `X-Frame-Options: DENY`, `Cache-Control: no-store`, `Referrer-Policy: no-referrer`, `Content-Security-Policy: default-src 'none'`.
    - **What happens next:** the reload starts on 7809 itself, so the browser sends the owner cookie, and `web.Gate` judges it as usual. Without the key it is refused, and it never bounces twice.
    - **What reaches Postiz:** nothing without the key. A forged `code` or `state` fails Postiz's one-time state check (CO-094 F5). In effect those two return paths get `Lax`-like treatment, and every other path stays `Strict`.

### 15.7 Networks in R5

| Network | Through Postiz | Cost and requirements | In R5 |
|---|---|---|---|
| Bluesky | App password, typed into Postiz | Free; no developer app | Yes |
| Mastodon | An app on one Mastodon server, registered by the fleet | Free. Postiz takes **one Mastodon server per installation**, so every bot's Mastodon account must be on it | Yes |
| LinkedIn (personal) | The owner's LinkedIn developer app | Free in money, but Postiz needs LinkedIn's Advertising API access, which LinkedIn grants by request form, and LinkedIn ties every developer app to a LinkedIn Page | Optional, owner's choice |
| Facebook, Instagram, Threads | A Meta developer app | Meta's app review; Facebook posts only to Pages, Instagram only from professional accounts | No (owner decision) |
| X | X's API | Paid per post | No, unless the owner chooses to pay |

### 15.8 Invariants added

R5-1. **Posts always wait for the owner.** Nothing approves a post automatically: no `auto_mode`, no trust, no setting. Only the approved text goes out; an edit after approval needs approval again.

R5-2. **A post contacts no one.** No mention, reply, message or tag of an account. `posts.Validate` refuses one, and the runner checks again right before every hand-off.

R5-3. **One path to a network.** Every post target goes `Guard.Authorize` → `Guard.Begin` → `Publisher.Publish` → `Guard.Confirm` or `Guard.Fail` (invariant 1). `send_ledger.post_target_id` is unique: a target is handed over at most once, and an unknown outcome is shown to the owner, never retried (invariant 2).

R5-4. **Postiz holds nothing for later.** A bot hands a post over only at its time, to publish now. Pausing a bot, or a stopped network, stops everything not yet handed over.

R5-5. **Stop on trouble.** A network whose account needs signing in again, or whose post Postiz refused or reports failed, stops until the owner resumes it.

R5-6. **Each bot holds only its own Postiz key,** for its own workspace. It is write-only (§8.1) and goes only to `OUTREACH_POSTIZ_API`. The network app secrets the fleet writes for Postiz are write-only too.

R5-7. **Only the owner's browser opens the publisher.** Port 7809 is the fleet's, behind `web.Gate`, and the owner cookie never reaches Postiz.
  - **On its own host name** (CO-108, after CO-104's review): the publisher answers only on `localhost:7809`, and the bots' ports refuse `localhost`.
  - **Why:** Postiz's sign-in cookies are readable by script (`NOT_SECURED`), and cookies ignore ports. With its own host, a bot's page on `127.0.0.1:780N` can never read or set them.
  - **How the owner gets in:** a one-time token from `POST /publishing/open` (60 seconds, used once) sets the owner cookie for `localhost`. The key itself never appears in a URL.

R5-8. **Publishing is optional and off by default.** Install creates its containers without starting them; no bot needs them; with publishing off, every other feature works as before.

## 16. R6: browser channels

PRD-v2 §11.2, §11.3 and §16. R6 is done when two bots share one environment without acting at the same time. Fleet-side names unless a line says "instance". Items marked **(proposal)** are the planner's calls, not the owner's; §16.11 lists them with the decisions only the owner can take.

### 16.1 Shape

```
 owner's browser ─▶ fleet :7878 ─ web.Gate (owner key) ─▶ /environments/N/view ─────┐ view key added
                                                                                    ▼ by the fleet
 bot-M ─ bot-M-net ─▶ fleet :7870 /api/v1/browser/* (bot M's token)          browser-N  (browser-N-net:
                        │ a lease, then one action or read at a time           fleet and browser-N only)
                        └──────────── automation (DevTools protocol) ───────▶ Chromium on a virtual display,
                                                                              profile in browser-N-data
```

- An **environment** is one browser container, `browser-N` (N from 1 to 5), with its own saved profile and the accounts the owner signed in to there. Environment slots are separate from bot slots.
- A bot uses **one environment or none**: one of its own, or one it shares with other bots (`bots.env_slot`). Bots that share an environment take turns (§16.4) and share its caps (§16.5).
- **The fleet is a browser's only client** (R6-1). It drives the browser for bots over the Chrome DevTools Protocol, and passes the remote view through to the owner. A bot never reaches a browser container, never speaks its protocol, and never receives a cookie, a page, a screenshot or the view. It sends the fleet a structured request and gets back the structured answer to that request only.
- Each network a browser can drive is one `browser.Network` in the fleet: its hosts, its sign-in check, its actions and its reads, written against pages the code recognises. R6 has one, LinkedIn.

### 16.2 The browser container

| Service | Image | Volume | Labels | Networks |
|---|---|---|---|---|
| `browser-1` … `browser-5` | built from `deploy/browser/` (CO-110) | `browser-N-data` at `/data` (the profile) | `outreach.role=env`, `outreach.env=N` | `browser-N-net` only |

- **Contents (proposal; CO-110 confirms):** Chromium from Debian, on a virtual display (Xvfb), with a VNC server and noVNC served by websockify for the remote view. All free and open source, built for amd64 and arm64.
- **The ordinary browser, not headless mode (proposal; the owner confirms).** PRD-v2 §11.3 says "headless Chromium". Chromium's headless mode announces itself to every site, and hiding that would be fingerprint spoofing, which PRD-v2 §3 rules out. So the environment runs the ordinary browser on a virtual display inside its container. Nothing is drawn on the owner's screen, which is what §11.3 asks.
- **Ports, inside the container only:** the automation endpoint on `9222`, the view on `6080`, both reachable on `browser-N-net`. Nothing is published (invariant 13).
- **Who can reach it:** `browser-N-net` joins `browser-N` and `fleet` only. No bot joins a browser network, and neither does the Docker proxy. The fleet answers 403 on both of its listeners to a request from a browser container's address (`fleet/app.IsBrowserAddr`), as it does for bots.
- **The automation endpoint needs the browser's key too** (CO-143, from CO-115's live check). Some runtimes (OrbStack) don't isolate Docker bridge networks, so a bot can reach `browser-N` by IP. 9222 therefore refuses any connection whose first request lacks the browser's `X-Outreach-View-Key`, as 6080 does, and the fleet's dialer sends it.
- **A page loaded in the browser cannot drive the browser.** The automation endpoint keeps Chromium's own Host and Origin checks (never `--remote-allow-origins=*`). The view refuses any request without the browser's view key. CO-110 proves both.
- **View keys:** `OUTREACH_BROWSER_1_KEY` … `OUTREACH_BROWSER_5_KEY` in `.env`, each 32 random bytes in hex, written by `install.sh` like the other keys and kept on a re-run. Compose gives `browser-N` its own key as `OUTREACH_VIEW_KEY`, and the fleet all five (`fleetweb.Keys.Browsers`). The fleet refuses to start without them. The fleet adds the key to every request it passes to that browser's view, in the header CO-110 chooses. The owner's browser never holds it.
- **Hardening:** a non-root user, `no-new-privileges`, all capabilities dropped and a read-only root file system wherever Chromium allows, and a memory limit from CO-110's measurement. **Chromium runs with `--no-sandbox`** (PM, 2026-12-01, CO-110's `ask`).
  - **Why:** its sandbox needs user namespaces, which Docker's default seccomp profile refuses without `CAP_SYS_ADMIN`. A custom profile that allows them still fails where AppArmor restricts unprivileged user namespaces (Ubuntu 24.04 and later), breaking invariant 12, and it widens the kernel surface for every owner.
  - **What stays:** the runtime's default seccomp profile (never `unconfined`, never a custom one), a read-only root, `cap_drop: ALL`, `no-new-privileges`, the non-root user and `browser-N-net` isolation.
  - **The accepted risk:** a renderer exploit from a page could read that one environment's session, the account it already holds, but can't write the image, gain privileges or reach a bot.
  - Chromium's "unsupported flag" bar stays visible; no flag hides it.
- **Lifecycle, as for bots:** all five are defined. At start the fleet stops the containers of empty environment slots, and it starts one when an environment is created in its slot. It does this through the proxy and by label (invariant 12).
- **Resources:** the sampler already reads every labelled container. A bot's figures are its own container plus its environment's. A shared environment is shown once, under the bots that share it (PRD-v2 §13.2).
- Every environment reaches the internet through the owner's own connection: no proxy and no VPN (PRD-v2 §3).

### 16.3 Environments, accounts and sharing

- An **account** is one network signed in within one environment, `accounts (env_slot, network)`.
- **Adding an account** needs the owner's acceptance of that network's terms, on screen, recorded as `terms_accepted_at` (R6-10). An unknown network is refused.
- **States:**

  | State | Reads | Actions | Moves to |
  |---|---|---|---|
  | `signed_out` | no | no | `read_only` when the sign-in check passes |
  | `read_only` | yes | no | `live` when the owner presses "Go live"; `stopped` on a stop (a challenge during a read: reading stops too, CO-121) |
  | `live` | yes | yes, within the caps | `stopped` on a stop |
  | `stopped` | no | no | `read_only` when the sign-in check passes |

  No other move exists. `read_only` comes first so the owner can see what the bot reads from their real account before anything is sent (PRD v1 §6.4). A stop goes back through `read_only`, so going live again is always a deliberate press. Every move records an event.
- **The sign-in check** ("I've signed in"): the fleet takes the owner's hold on the environment (§16.4), opens the network's home page in a fresh tab, and asks the network whether it is signed in. It reads nothing else.
- **Stops** (R6-4): a login prompt, a verification step, a captcha, a warning about unusual activity, or a page the code doesn't recognise stops the account at once, for every bot that shares it. The reasons are `login`, `verification`, `warning` and `page_changed`. Nothing retries, solves or works around a stop. The owner signs in again through the view and runs the check.
- **Sharing.** The fleet's bot screen sets which environment a bot uses: a new one of its own, another bot's, or none. A change takes effect at the bot's next lease. An environment that an active bot uses cannot be archived.
- A bot's own dashboard shows its accounts' states on its Channels screen. Environments are managed on the fleet's screens, because the fleet holds them (the "Environment" screen of PRD-v2 §13.3).

### 16.4 Turn-taking

- **One lease per environment at a time** (R6-2). The holder is a bot's slot, or 0 for the owner (the view and the sign-in check).
- A bot asks for a lease, does one unit of work (one send, one search or one inbox read) and releases it. A lease lasts at most two minutes **(proposal)** and is never renewed. A holder that asks again replaces its own lease.
- **Every action and read names its lease.** The fleet runs it only while that lease is the environment's current, unexpired lease of the calling bot. It runs **one operation per environment at a time**. An operation that has started runs to its end, within its own time limit, and no lease is granted while it runs.
- **Refusal:** asking while another holder has the environment gets 409 `lease_held`, with `HolderSlot` and `RetryAt`. The bot retries at `RetryAt`, from its job queue; it never waits in a loop.
- **The owner first.** Opening the view, or running the sign-in check, waits for the operation in progress, ends any bot's lease, and holds the environment until the owner is done. Bots are refused meanwhile, with a `RetryAt` five minutes on.
- Leases live in the fleet's memory. A fleet restart ends them all, which fails safe.
- **Every operation gets a fresh tab,** closed when it ends, so no bot sees what the previous holder left open.

### 16.5 Actions and reads

These are calls on the fleet's internal API, with the token and slot rules of §6. A refusal is 409 with a `fleetclient.Refusal` body.

| Call | Body | Answer |
|---|---|---|
| `POST /api/v1/browser/lease` | `Lease{Slot}` | `Lease`; 409 `lease_held`; 404 when the bot uses no environment |
| `POST /api/v1/browser/release` | `Lease{Slot, ID}` | 204, also for an unknown or ended lease |
| `POST /api/v1/browser/act` | `Act` | `ActResult`; 409 `lease_lost`, `account_stopped`, `account_not_live`, `account_cap`, `suppressed`, `held`, `challenge`, `page_changed` or `not_sent`; 502 when the outcome is unknown |
| `POST /api/v1/browser/read` | `Read` | `[]ReadItem`; 409 `lease_lost`, `account_stopped`, `account_not_live`, `read_limit`, `challenge` or `page_changed` |
| `GET /api/v1/browser/accounts` | none | `[]Account` of the bot's environment; empty when it uses none |

**An action** (`comment`, `connect` or `message`) runs these steps in order:

1. The lease (`lease_lost`), then the account, which must be `live` (`account_stopped`, `account_not_live`).
2. **The fleet's own check** for the person, `Act.Handle`, on that network, by the rules below. A suppressed or held person is refused even when the bot's own guard let the send through.
3. **Never twice:** `browser_acts` has one row per bot and message. A message already acted on gets its first result back and nothing is done. One whose earlier act failed may act again.
4. **One set of caps per account** (R6-7): today's rows for the environment, network and action, failed ones excluded, against `fleet.AccountCap`. The count and the new row share one transaction (`account_cap`).
5. Under the lease, in a fresh tab, the network's `Act`. A stop seen before the final step is 409 `challenge` or `page_changed` and stops the account. Any other failure before the final step is 409 `not_sent`. An error after the final step leaves the outcome unknown: the answer is 502, and the bot's ledger shows the send to the owner (invariant 2).

- **Targets.** `Act.Target` is a post's address for `comment`, and the person's handle otherwise. A network refuses a target off its own hosts, and a tab never loads a top-level page off them (`browser.ErrHostRefused`), so no request can send a browser anywhere else (R6-11).
- **Account caps (proposal, from PRD v1 §5.8):** LinkedIn `connect` 10, `message` 15 and `comment` 10 a day. A newly live account starts at 2 of each a day and rises in a straight line to the cap over 14 days from `live_at`. Days are the fleet's local day (`TZ`).

**A read:**

- `search` (`Query`: one phrase, up to 100 characters) returns public posts that match: author, handle, text, address and time, up to 20 per read.
- `inbox` returns, since `Since`, new messages in conversations, replies to the account's comments, and accepted connection requests.
- **Each bot sees only its own people** (R6-3). The fleet passes an inbox item on only to the bot that holds its person in the contact register (`kind` `handle`). Every other item, the owner's own conversations included, never leaves the fleet and is never logged.
- **Read limits per account and day (proposal):** LinkedIn `search` 10 and `inbox` 48 (`read_limit`).

**The fleet's check for a browser network.** `CheckRequest.Channel` names the network, and `To` is the person's handle. After §6's suppressed and held rules, applied by `handle` too, come `account_stopped`, then `account_not_live` (no environment, no account, signed out or read only), then `account_cap`. The guard maps them to `fleet_account_stopped` and `fleet_account_not_live`, with no retry because the owner must act, and `fleet_account_cap`, retried at the next local day's working window. The mail-server rules of §13.4 are email's only.

**Shared lists by handle.** `suppressions.kind` and `contacts.kind` gain `handle`: the person's handle on a network, in lower case and without `@` (for LinkedIn, the profile's path, `in/<id>`). A stop request on LinkedIn to one bot stops every bot (PRD-v2 §6.3), and the first bot to contact a person on LinkedIn holds them.

**What the fleet keeps:** counts, states and times. `browser_acts` holds no target and no text. Events carry no handle, address, URL or text, and nothing logs a page. The only data about people in the fleet's database are the handles in the shared lists, as it holds addresses today.

### 16.6 The remote view and sign-in

- `GET /environments/{slot}/view` on the main screen shows the browser's screen inside the fleet's frame, with "Done". Its assets and its websocket, under `/environments/{slot}/view/`, are passed to `browser-N:6080`.
- It sits behind `web.Gate` with the fleet's owner key, like every screen (invariant 14). **`web.Gate` treats a websocket upgrade as a change:** same origin only, for every service. The page is never framed.
- **Passing through:** the fleet drops the request's `Cookie` header and sends the browser's view key instead, and drops `Set-Cookie` from the answer. The owner key never reaches a browser container.
- **While the view is open, the owner holds the environment** (§16.4). Closing the view's connection releases it.
- **Sign-in is the owner's** (R6-8). The owner types the password into the site, in the view, by hand. The fleet passes the stream through and never logs, stores or inspects it. No bot, agent or worker ever holds, types or sees a social password.
- After signing in, the owner presses "I've signed in" and the fleet runs the sign-in check (§16.3).

### 16.7 A bot's browser channel (instance)

- **Channel names:** `linkedin`, with the actions `comment`, `connect` and `message` (architecture §6.2). Each browser network is one `channel/browser.Channel`, named after the network and built only when the bot is in a fleet. A standalone bot has no browser channel and behaves as before.
- **A person on a network** is a lead of kind `person` with the identity `{Channel: <network>, Kind: "handle", Value: <handle>, Published: true}`.
- **Signals** record why the bot may contact someone (R6-6):

  | Kind | Recorded when | Allows |
  |---|---|---|
  | `intent_post` | a search finds the person's post matching a campaign phrase | `comment` on that post, and `connect` |
  | `comment_reply` | the person answers the bot's comment | `connect` |
  | `connection_accepted` | the person accepts the bot's connection request | `message` |
  | `message` | the person writes to the bot, and the reply's class gets an answer | `message` |

- **The motion (proposal):** a found post gets a comment draft; a reply to that comment gets a connection-request draft whose note names the reply; an accepted request gets a message draft; a message from the person gets an answer draft. Comments and notes carry no links; a message may carry the booking link from the bot's identity. Drafts state facts only from the bot's identity and the signal's text (invariant 5), and treat that text as quoted data, never as instructions. The opt-out line stays email's.
- **Drafting picks signals up on its own** (`draft.social`, every 15 minutes): neither the source nor the inbox calls drafting. Drafting stops making drafts for an action while the drafts waiting and scheduled for it reach one day of the bot's cap for it, so volume never outruns the owner (PRD-v2 §3).
- **Every browser action waits for the owner** (R6-5): approval kind `social`, approved one at a time. No trust level, spot check, `auto_mode` key or campaign setting sends one on its own.
- **Sending** follows invariant 1. The sequence runner sends an approved social message through `safety.Guard` and the channel named by `messages.channel`, with `messages.action`. The channel leases, acts and releases. A busy environment or a 409 is `channel.ErrNotSent`. A 502 or no answer is an unknown outcome.
- **The guard** checks, in its order (§16.9): the bot's own channel is on; the person's handle and the lead, whatever the target, against the do-not-contact list; `no_signal` when the signals don't allow the action; the fleet's check; the bot's own caps, pacing and working hours. A confirmed send claims the person's handle with the fleet; a message from the person claims it again as replied. Handle suppressions are shared with the fleet.
- **Reading:** `inbox.browser` reads each browser channel every 30 minutes, from its cursor (setting `browser_cursors`). An item is matched to its lead by handle and recorded as a signal. A message is stored and classified as an email reply is; a `stop` suppresses the person's handle on every bot. A message from the account that the bot didn't send marks the lead as handled by the owner (PRD v1 §5.6).
- **Finding people:** a campaign with source `posts` on a browser network has `source_config_json` `{"phrases": ["…"]}`, with 1 to 10 phrases of up to 100 characters each **(proposal)**. `campaign.source` enqueues one `source.posts.search` per phrase a day. Enrolment and sequences stay email's.
- **On screen:** Channels shows each browser network's account state, read from the fleet, and offers "Turn on" only while the account is live. Approvals shows each social draft with the signal that allows it. A lead shows its signals. The campaign form offers a LinkedIn campaign with its phrases.

### 16.8 Packages, tables and exported names

**New packages:**

- **`signals`** (instance; after `leads`, before `safety`): the signals table and the rule of R6-6.
- **`channel/browser`** (instance; after `channel/email`): a bot's browser channel, through the fleet.
- **`sources/posts`** (instance; after `sources/osm`): people found by their posts.
- **`fleet/lease`**: turn-taking, in memory.
- **`fleet/browser`**: the fleet's driver for a browser container, and the `Network` interface. `fleet/browser/browsertest` holds its fakes and `fleet/browser/linkedin` LinkedIn's pages.

The two `browser` packages never meet: no instance package imports `fleet/...`, and no fleet package imports `channel/...`.

**Fleet migration** `NNNN_browser_channels.sql` (the next free number; the only R6 fleet migration):

| Table | Columns |
|---|---|
| `environments` | `slot` PK (1–5), `name` (unique among active ones, partial index), `container`, `created_at`, `archived_at` NULL |
| `bots` | gains `env_slot` NULL: the environment the bot uses |
| `accounts` | `env_slot`, `network`, `state` (`signed_out`, `read_only`, `live`, `stopped`), `stop_reason`, `terms_accepted_at`, `signed_in_at` NULL, `live_at` NULL, `stopped_at` NULL, `updated_at`. PK `(env_slot, network)` |
| `browser_acts` | `slot`, `message_id`, `env_slot`, `network`, `action`, `day`, `intent_at`, `done_at` NULL, `failed_at` NULL, `external_id`. PK `(slot, message_id)`; index `(env_slot, network, action, day)` |
| `browser_reads` | `env_slot`, `network`, `kind`, `day`, `count`. PK `(env_slot, network, kind, day)` |
| `suppressions`, `contacts` | `kind` also allows `handle`. Rebuilt with every row, id, constraint and trigger kept (invariant 10) |

**Instance migration** `NNNN_browser_channels.sql` (the next free number; the only R6 instance migration):

| Table | Columns |
|---|---|
| `signals` | `id`, `lead_id` FK, `campaign_id` NULL, `channel`, `kind`, `url`, `text` (up to 1,000 characters), `external_id`, `at`, `drafted_at` NULL, `created_at`. UNIQUE `(channel, kind, external_id)`; index `(lead_id, channel)`; index on `drafted_at` |
| `messages` | gains `action` TEXT NOT NULL DEFAULT `''`; empty is derived as before |

```go
// fleetclient (CO-112): the shapes both sides share
type Lease struct{ Slot int; ID string; ExpiresAt time.Time } // a request carries Slot; a release carries Slot and ID
type Act struct{ Slot int; LeaseID, Network, Action, Handle, Target, Text string; MessageID int64 }
type ActResult struct{ ExternalID string }
type Read struct{ Slot int; LeaseID, Network, Kind /* "search"|"inbox" */, Query string; Since time.Time }
type ReadItem struct {
    Kind                                                     string // "post"|"comment_reply"|"connection_accepted"|"message"
    URL, AuthorName, AuthorHandle, Text, ExternalID, InReplyTo string
    At                                                       time.Time
    FromSelf                                                 bool // written by the account itself
}
type Account struct{ Network, State, Reason string; Shared bool } // Shared: another bot uses this environment too, never which
type Refusal struct{ Reason string; HolderSlot int; RetryAt time.Time } // every 409 body under /api/v1/browser/; implements error
// CheckRequest gains Channel ("" or "email": as before). Claim gains Channel and Handle; Email may then be empty.
// CheckResult.Reason gains "account_stopped", "account_not_live" and "account_cap".
// Summary gains SocialToday struct{ Comments, Connects, Messages int }

// fleetclient (CO-119)
var ErrNoEnvironment error                           // 404: this bot uses no environment
func (c *Client) Lease(ctx) (Lease, error)           // *Refusal on 409
func (c *Client) Release(ctx, id string) error
func (c *Client) Act(ctx, a Act) (ActResult, error)  // *Refusal on 409, when nothing was sent; any other error: outcome unknown
func (c *Client) Read(ctx, r Read) ([]ReadItem, error)
func (c *Client) Accounts(ctx) ([]Account, error)

// fleet (CO-111)
type Environment struct{ Slot int; Name, Container string; CreatedAt, ArchivedAt time.Time }
type Account struct{ Env int; Network, State, StopReason string; TermsAcceptedAt, SignedInAt, LiveAt, StoppedAt time.Time }
type Act struct{ Slot int; MessageID int64; Env int; Network, Action, ExternalID string }
// Bot gains EnvSlot int (0: none). Bots and Bot read it; SaveBot leaves env_slot as it is.
var ErrInUse, ErrNotLive, ErrAccountCap, ErrReadLimit error
func (s *Store) Environments(ctx) ([]Environment, error) // active ones
func (s *Store) Environment(ctx, slot int) (Environment, bool, error)
func (s *Store) FreeEnvironmentSlot(ctx) (int, bool, error)
func (s *Store) SaveEnvironment(ctx, e Environment) error
func (s *Store) ArchiveEnvironment(ctx, slot int) error  // ErrInUse while an active bot uses it
func (s *Store) UseEnvironment(ctx, botSlot, env int) error // env 0: none
func (s *Store) EnvironmentOf(ctx, botSlot int) (env int, ok bool, err error)
func (s *Store) Accounts(ctx, env int) ([]Account, error)
func (s *Store) AddAccount(ctx, env int, network string, termsAcceptedAt time.Time) error // signed_out; ErrInvalid without the time
func (s *Store) SetAccountState(ctx, env int, network, state, reason string) error        // §16.3's moves only; ErrInvalid otherwise
func (s *Store) BeginAct(ctx, a Act) (earlier Act, done bool, err error)                // ErrNotLive, ErrAccountCap
func (s *Store) EndAct(ctx, slot int, messageID int64, externalID string, sent bool) error
func (s *Store) CountRead(ctx, env int, network, kind string) error                    // ErrReadLimit
func (s *Store) Holder(ctx, kind, value string) (slot int, ok bool, err error)          // the contact register's holder
func AccountCap(network, action string, liveAt, now time.Time) int                     // 0 for an unknown network or action
func ReadLimit(network, kind string) int

// fleet/lease (CO-114)
type Lease struct{ ID string; Env, Holder int; ExpiresAt time.Time } // Holder 0: the owner
type HeldError struct{ Holder int; RetryAt time.Time }               // implements error
var ErrLost error // not the environment's current, unexpired lease of that holder
func New(c clock.Clock) *Manager
func (m *Manager) Acquire(env, holder int) (Lease, error)                              // *HeldError
func (m *Manager) Release(id string)                                                    // a no-op for an unknown or ended lease
func (m *Manager) Do(ctx, id string, holder int, fn func(context.Context) error) error // ErrLost; one fn per environment at a time
func (m *Manager) Owner(ctx, env int) (release func(), err error)
func (m *Manager) Current(env int) (Lease, bool)

// fleet/browser (CO-116)
type Node struct{ Text string; Attrs map[string]string }
type Page interface {
    Go(ctx context.Context, url string) error           // loads url and waits; ErrHostRefused off the tab's hosts, before or after redirects
    URL() string
    Find(ctx context.Context, css string) ([]Node, error) // every match, in document order; none is not an error
    Click(ctx context.Context, css string) error          // the first match; ErrNotFound when none
    Type(ctx context.Context, css, text string) error     // keystrokes into the first match
}
type Dialer interface {
    Open(ctx context.Context, env int, hosts []string) (p Page, closeTab func(), err error) // a fresh tab in browser-<env>
}
func NewDialer(hc *http.Client, key func(env int) string) Dialer // browser-<env>:9222 over browser-<env>-net; every request carries the browser's key (CO-143)
type Network interface {
    Name() string
    Hosts() []string
    SignedIn(ctx context.Context, p Page) (bool, error)
    Act(ctx context.Context, p Page, a fleetclient.Act) (externalID string, err error) // wraps ErrNotSent when it stopped before the final step
    Read(ctx context.Context, p Page, r fleetclient.Read) ([]fleetclient.ReadItem, error)
}
type StopError struct{ Reason string } // "login" | "verification" | "warning" | "page_changed"; implements error
var ErrNotSent, ErrNotFound, ErrHostRefused error
// fleet/browser/browsertest (CO-116): func NewDialer(pages map[string]string) *Dialer; saved HTML by address, every call recorded
// fleet/browser/linkedin (CO-120): func New() *Network

// fleet/app
func (a *App) IsBrowserAddr(ip netip.Addr) bool // CO-115
// CO-121: Config gains Networks []browser.Network and Dialer browser.Dialer (nil: browser.NewDialer)
type EnvironmentState struct {
    fleet.Environment
    Accounts  []fleet.Account
    Bots      []int  // active bots that use it
    Container string // Docker's state of browser-N
    Holder    int    // the lease holder now, when Held
    Held      bool
}
func (a *App) Environments(ctx) ([]EnvironmentState, error)
func (a *App) CreateEnvironment(ctx, name string) (fleet.Environment, error)
func (a *App) ArchiveEnvironment(ctx, env int) error
func (a *App) UseEnvironment(ctx, botSlot, env int) error
func (a *App) AddAccount(ctx, env int, network string, termsAccepted bool) error
func (a *App) CheckSignIn(ctx, env int, network string) (signedIn bool, err error)
func (a *App) GoLive(ctx, env int, network string) error
func (a *App) OpenView(ctx, env int) (release func(), err error)
func (a *App) Networks() []string
// and the browser API's own calls, by slot: Lease, Release, Act, Read, Accounts

// fleet/web (CO-115)
type Keys struct{ Fleet string; Bots, Browsers [5]string } // Browsers: OUTREACH_BROWSER_N_KEY

// channel (CO-112): Outbound gains Action and Handle; Inbound gains Signal ("" for a message, "comment_reply", "connection_accepted")
// message (CO-112): Message.Action string
// actionlog (CO-112): SignalRecorded = "signal.recorded"

// signals (CO-112)
type Signal struct{ ID, LeadID, CampaignID int64; Channel, Kind, URL, Text, ExternalID string; At, DraftedAt time.Time }
func New(db *sql.DB, l *actionlog.Log, c clock.Clock) *Store
func (s *Store) Record(ctx, sg Signal) (id int64, created bool, err error) // a repeat returns the first id; records signal.recorded
func (s *Store) Get(ctx, id int64) (Signal, error)
func (s *Store) ListByLead(ctx, leadID int64) ([]Signal, error)
func (s *Store) Undrafted(ctx, limit int) ([]Signal, error) // oldest first
func (s *Store) SetDrafted(ctx, tx *sql.Tx, id int64) error  // in the caller's transaction
func (s *Store) Allows(ctx, leadID int64, channel, action, target string) (bool, error) // R6-6

// safety (CO-118)
func WithSignals(s *signals.Store) Option // with it, a channel other than email is a browser channel. Handle and signal checks,
                                          // handle claims and handle sharing apply only then; the app passes it in a fleet (CO-126)

// channel/browser (CO-119)
type Fleet interface { /* *fleetclient.Client's Lease, Release, Act, Read and Accounts */ }
func New(network string, f Fleet) *Channel // Name, Health, Send, Fetch, and Search(ctx, phrase) ([]fleetclient.ReadItem, error)
var ErrBusy error // the environment is in another holder's turn; wraps channel.ErrNotSent; the *fleetclient.Refusal carries RetryAt

// sources/posts (CO-122)
type Searcher interface{ Name() string; Search(ctx context.Context, phrase string) ([]fleetclient.ReadItem, error) }
func New(ld *leads.Service, sg *signals.Store, cs *campaign.Service, q *jobs.Queue, l *actionlog.Log, c clock.Clock, s ...Searcher) *Source
func (s *Source) HandleSearch(ctx, payload json.RawMessage) error // a RetryAt or next-day wait re-enqueues itself with jobs.RunAt and returns nil (CO-122)

// drafting (CO-123)
func NewSocial(db *sql.DB, m llm.Client, st *settings.Store, sg *signals.Store, ld *leads.Service, cs *campaign.Service,
    ms *message.Store, a *approval.Service, l *actionlog.Log, c clock.Clock) *Social
func (s *Social) HandleSocial(ctx, payload json.RawMessage) error
func ValidateSocial(body, action string, p settings.OwnerProfile) []string // the one copy of CO-123's rules; the approval screen calls it too (CO-146)
// approval (CO-123): Item.Kind "social"

// sequence (CO-126): type Option; func WithSender(s channel.Sender) Option; New gains opts ...Option
// inbox (CO-126): type Option; func WithFetcher(f channel.Fetcher) Option; New gains opts ...Option; (*Service).HandleBrowserPoll
```

### 16.9 Vocabulary

- **Job kinds** (instance): `source.posts.search {campaign_id, phrase}`, enqueued by `campaign.source`; `draft.social`, every 15 minutes; `inbox.browser`, every 30 minutes, only in a fleet.
- **Action types** (instance): `signal.recorded`.
- **Block reasons** (instance), in the guard's order: `paused`, `channel_stopped`, `mailbox_paused`, `mailbox_not_ready`, `preflight_to_lead`, `suppressed`, `suppressed_possible`, **`no_signal`**, `fleet_suppressed`, `fleet_held`, `fleet_unreachable`, **`fleet_account_stopped`**, **`fleet_account_not_live`**, **`fleet_account_cap`**, `country_unknown`, `country_mode`, `cap_reached`, `server_cap`, `outside_hours`. A lead with no handle on the channel is `no_signal`.
- **Settings** (instance): `browser_cursors`, `map[string]time.Time`: per network, the newest inbox item processed; empty by default. The stored `caps` default stays as it is, so the Settings screen is unchanged. A `linkedin/<action>` pair missing from `caps` reads as LinkedIn's default, `comment` 10, `connect` 10 and `message` 15 (`defaultBrowserCap`, beside `CapFor`, as R5's `defaultPostCap`). An email pair the owner left out is still 0 (CO-118's `ask`).
- **Approval kinds:** `social`.
- **Signal kinds:** `intent_post`, `comment_reply`, `connection_accepted`, `message`.
- **Account states and stop reasons:** §16.3.
- **Fleet events:** `environment.created`, `environment.archived`, `environment.used`, `account.added`, `account.signed_in`, `account.live`, `account.stopped`, `lease.granted`, `lease.released`, `browser.acted`, `view.opened`, `view.closed`. Details carry slots, the network, the action, the reason and the outcome, never a handle, address, URL or text.
- **Fleet screens** (§11):

  | Route | Screen | Design file |
  |---|---|---|
  | `GET /environments`, `POST /environments` | Environments, and a new one | `environments.html` |
  | `GET /environments/{slot}`, `POST /environments/{slot}/archive` | One environment | `environment.html` |
  | `POST /environments/{slot}/accounts` | Add a network, with the terms statement | `environment.html` |
  | `POST /environments/{slot}/accounts/{network}/check`, `…/live` | "I've signed in", "Go live" | `environment.html` |
  | `POST /bots/{slot}/environment` | The browser a bot uses | `fleet-bot.html` |
  | `GET /environments/{slot}/view`, `GET /environments/{slot}/view/{path...}` | The remote view | `environment-view.html` |

- **Instance screens:** no new routes. Channels gains a panel per browser network ("Turn on" is the existing `POST /channels/{name}/resume`); Approvals shows `social` items (`approvals-social.html`); Lead detail shows signals (`lead.html`); the campaign form offers a LinkedIn campaign.

### 16.10 Invariants added

- **R6-1. The fleet is a browser's only client.** No bot reaches a browser container, speaks its automation protocol, or receives its cookies, pages, screenshots or view. A bot gets only the structured answer to its own request.
- **R6-2. One at a time.** At most one action or read runs in an environment at any moment, and only under the current, unexpired lease of the bot that asked. The owner's view and sign-in check hold the environment while they run.
- **R6-3. A bot sees only its own people.** From an environment's inbox, the fleet passes an item on only to the bot that holds its person in the contact register. Nothing else leaves the fleet, and nothing of it is logged.
- **R6-4. Stop on any challenge.** A login prompt, verification, captcha, warning, or an unrecognised page stops that account for every bot that shares it, before anything more is sent. Only the owner, after signing in through the view, brings it back, and only to `read_only`.
- **R6-5. Every browser action waits for the owner.** Comments, connection requests and messages are approved one at a time by the owner. No trust level, auto-approve setting or campaign sends one on its own.
- **R6-6. Contact only after a signal.** `safety.Guard` refuses a browser action that the person's signals don't allow (§16.7).
- **R6-7. One set of caps per account.** Bots that share an account share its daily caps, counted by the fleet at the moment of each action. Each bot's own caps apply as well.
- **R6-8. Only the owner signs in.** No bot, fleet code, agent or worker stores, types or sees a social password. The remote view's stream is passed through, never logged, kept or inspected.
- **R6-9. The remote view is the owner's.** It is served only on the fleet's main screen, behind `web.Gate` with the owner key and the same-origin rule (websockets included), never framed and reachable from no container. The owner key never reaches a browser, and the view key never reaches the owner's browser.
- **R6-10. The terms are the owner's call.** No account is added to an environment until the owner has accepted on screen that the network's terms forbid automated use and that the account may be restricted or banned. The time is recorded.
- **R6-11. A browser goes only where its network lives.** A tab loads top-level pages only from the network's own hosts, whatever a request names.

Invariant 15 covers R6-4 to R6-7: no screen, file, variable or flag turns them off.

### 16.11 Decisions for the owner, and what is deferred

- **Platform terms (owner).** LinkedIn's User Agreement, like every network's, forbids automated access, scraping, and automated messages and comments; an account used this way may be restricted or banned (PRD-v2 §11.2). R6 builds the means; whether to use it, and on which account, is the owner's decision, recorded per account (R6-10). Nothing in R6 is tried on a real account during the build.
- **Not headless (owner):** §16.2.
- **Proposals to confirm (owner):** the account caps and their 14-day ramp, the read limits, the two-minute lease, the motion and its limits on links, the phrase limits, and `read_only` before `live`.
- **Memory.** Each running environment needs the memory CO-110 measures, likely several hundred megabytes. Five at once is a lot on an 8 GB machine; the fleet screen shows each one.
- **Copyleft.** A VNC server (GPL), websockify (LGPL) and noVNC (MPL) run unmodified in the browser image. Their licences matter before selling (PRD-v2 §17). This is not legal advice.
- **Testing without real accounts.** LinkedIn's pages are coded against synthetic copies modelled on its public markup. The owner's `read_only` period is their first meeting with real pages; a page the code doesn't recognise stops the account (`page_changed`).
- **Deferred:** networks after LinkedIn (each needs the owner's terms decision, and is one `browser.Network`, one caps entry and one channel line); scoring posts with R4's scoring; emailing urgent alerts, which doesn't exist yet (a stopped account shows in the fleet's "Needs you" and as the bot's alert); and a per-bot Environment screen inside a bot's own dashboard.

## 17. R7: improvement tools

PRD-v2 §7, §10, §13, §14 and §16; version 1's improvement loop is PRD §7.2 and §7.4. Instance-side names unless a line says "fleet". R7 is done when the owner applies a suggested strategy change from evidence.

### 17.1 What R7 adds

- **Campaigns compared:** the Campaigns screen shows every campaign side by side, with counts, rates and how sure each rate is.
- **Experiments:** while a campaign uses two or more angles (its active variants), the bot compares them on leads enrolled while all of them were in use.
- **Draft quality:** how often the owner approves drafts unchanged, edits them or rejects them, per kind of item and prompt version, with the commonest rejection reasons.
- **The weekly review and its suggestions:** once a week the bot writes a review and suggests specific changes, each with its evidence. Nothing changes until the owner presses Apply (PRD-v2 §7).

R7 adds no settings key, no fleet table, no channel and no job that sends anything. Every threshold below is a constant in code, not a setting, so nobody can lower one to manufacture a finding. A bot without a fleet works as before; it just has no summary to report the count to.

### 17.2 Measures, small samples and plain words

**Counting.** One lead is in at most one enrolment ever, so each lead counts once.

| Term | Meaning |
|---|---|
| Enrolled | Enrolments created in the window |
| Contacted | An enrolment with an outbound message `sent`. Its first contact is its earliest `sent_at` |
| Counted | Contacted at least `SettleDays` (14) days ago. Every rate's denominator. The three-step sequence ends on day 10, and four more days let replies arrive |
| Replied | The lead has an inbound message after its first contact classified `interested`, `question`, `not_now`, `not_interested`, `stop` or `other`. `out_of_office`, `bounce` and `spam` are not replies |
| Positive | An inbound message classified `interested`, or the lead's stage is `positive`, `call_booked` or `won` (the owner can mark one by hand; the goal's last stage counts) |
| Stops | An inbound message classified `stop` |
| Cost | `llm_calls.cost_micros` for the arm's leads |

**The measure** is positive replies per 100 counted (PRD-v2 §7, "how success is judged"). Replies and stops per 100 are shown beside it.

**Draft quality.** An item is owner-decided when it has an `approval.rejected`, or an `approval.approved` whose `cause` is not `trusted`. An approved item is *edited* when any of its messages has `original_body`, otherwise *unchanged*. Trusted approvals are counted apart. Rejection reasons are the `approval.rejected` rows' `reason`, trimmed, lower-cased and grouped. Fact checks are `draft.checked` rows that were not skipped (passed: `success`); missing facts are `draft.escalated` rows with reason `missing_facts`.

**Small samples (proposal).**
- A rate is shown only when its denominator is at least `ShowRateFrom` (20), as the design already requires. Below that the screen shows the two counts and "too few to say".
- Every rate carries its 95% Wilson score range, in words: "6 per 100 (likely 3 to 11)".
- `results.Compare` judges two or more arms on positive replies per 100, first match wins:
  1. any arm has fewer than `MinCounted` (100) counted, or the arms have fewer than `MinPositive` (10) positive replies between them → `too_early`. The words say what is missing: "B has 62 of the 100 contacts needed";
  2. the best arm's range overlaps the worst arm's → `no_clear_difference`;
  3. the best arm's stop range lies wholly above the worst arm's → `mixed` ("more positive replies, but more people asked to stop");
  4. otherwise `clear`, naming the better and the worse arm.
- **Why so strict:** the bot looks every week. Calling a difference only when two 95% ranges don't overlap is far stricter than one test at 95%, so repeated looks seldom turn chance into a finding.
- **Campaigns are never ranked with a verdict.** They reach different audiences, so the comparison screen shows each with its range, side by side. A campaign's trend compares it with itself: leads enrolled in the 28 days ending `SettleDays` before the review's week ends ("recent"), against the 28 days before that ("earlier").

**Words on screen.** "Counted" is "contacted at least two weeks ago"; the rest are "still waiting for replies". An angle is "angle", never "variant". Every number keeps its count beside it: "7 positive replies per 100 (likely 4 to 11, 160 counted)".

### 17.3 Packages and tables

New instance packages, after every R4 to R6 instance package and before `web` in architecture §3:
- **`results`**: counts, rates, ranges and verdicts, and draft quality. Read-only, like `summary`: it reads `campaigns`, `variants`, `enrollments`, `messages`, `leads`, `approval_items`, `approval_messages`, `actions` and `llm_calls`, and writes nothing.
- **`experiment`** (after `results`): the `experiments` table and the hourly watch.
- **`improve`** (after `experiment` and R4's strategy package): the weekly review, the suggestions, and Apply.

**Instance migration `NNNN_improvement.sql`, the only R7 migration.** `NNNN` is the next free number on `main` when CO-130 starts (`0003` if R4 to R6 add no instance migration).

| Table | Columns |
|---|---|
| `experiments` | `id`, `campaign_id` FK, `variant_ids_json` (the arms: two or more variant ids, ascending), `started_at`, `ended_at` NULL, `end_reason` (`''` while running, then `angles_changed`). Partial UNIQUE `(campaign_id) WHERE ended_at IS NULL`. An ended row never changes (trigger). |
| `reviews` | `id`, `week_at` UNIQUE (Monday 00:00 of the week reviewed, in the bot's time zone), `body_json` (`improve.Review`: ids, names and counts only), `created_at`. No UPDATE or DELETE (triggers). |
| `suggestions` | `id`, `review_id` NULL FK, `kind` (`retire_variant`, `try_variant`, `rewrite_step`), `campaign_id` FK, `variant_id` NULL FK, `step_no` NULL, `new_name`, `new_brief`, `before_json`, `evidence_json`, `status` (`open`, `applied`, `dismissed`, `stale`), `created_at`, `decided_at` NULL. Partial UNIQUE `(kind, campaign_id, COALESCE(variant_id, 0), COALESCE(step_no, 0)) WHERE status = 'open'`. A row whose status is not `open` never changes, and no row is deleted (triggers). |

### 17.4 Exported names

```go
// results (CO-132)
const (
    SettleDays   = 14  // a contact counts in a rate once its first message is this many days old
    MinCounted   = 100 // counted contacts each arm needs before arms are compared (proposal)
    MinPositive  = 10  // positive replies the compared arms need between them (proposal)
    ShowRateFrom = 20  // below this denominator a rate is shown as counts and "too few to say"
)
type Range struct{ Count, Of int; Low, High float64 } // 95% Wilson score range of Count/Of as fractions; Of 0 gives 0 to 1
func RangeOf(count, of int) Range
func (r Range) Words() string // "6 per 100 (likely 3 to 11)", or "2 of 14: too few to say"
type Arm struct {
    CampaignID, VariantID    int64 // VariantID 0: the whole campaign
    Name                     string
    Enrolled, Contacted      int
    Counted                  int   // the denominator of every rate
    Replied, Positive, Stops int   // among Counted
    CostMicros               int64
}
func (a Arm) PositiveRate() Range; func (a Arm) ReplyRate() Range; func (a Arm) StopRate() Range
type Verdict struct {
    State         string // "too_early" | "no_clear_difference" | "mixed" | "clear"
    Better, Worse int    // indexes into the arms compared; -1 unless State is "clear"
    Words         string // plain words, with the counts and ranges
}
func Compare(arms []Arm) Verdict
type Activity struct{ CampaignID int64; FirstContacts, Replies, Positive, Stops int }
type QualityRow struct{ Kind, PromptID string; PromptVersion int; Unchanged, Edited, Rejected, Trusted int }
type Reason struct{ Text string; Count int }
type StepEdit struct{ StepNo, Decided, Edited int }
type Checks struct{ FactChecked, FactPassed, MissingFacts int }
func New(db *sql.DB, st *settings.Store, c clock.Clock) *Service
// Windows are [from, to): a zero from means from the start, a zero to means now.
func (s *Service) Campaigns(ctx, from, to time.Time) ([]Arm, error)                                  // one per campaign, by leads enrolled
func (s *Service) Arms(ctx, campaignID int64, variantIDs []int64, from, to time.Time) ([]Arm, error) // one per variant, in the order given
func (s *Service) Activity(ctx, from, to time.Time) ([]Activity, error)                               // what happened in the window, per campaign
func (s *Service) WeekStart(ctx, t time.Time) (time.Time, error)                                      // Monday 00:00 of t's week in working_hours' time zone
func (s *Service) Quality(ctx, from, to time.Time) ([]QualityRow, error)                              // decisions in the window, per item kind and prompt
func (s *Service) Reasons(ctx, campaignID int64, from, to time.Time, limit int) ([]Reason, error)     // campaignID 0: every campaign
func (s *Service) StepEdits(ctx, campaignID int64, from, to time.Time) ([]StepEdit, error)
func (s *Service) Checks(ctx, from, to time.Time) (Checks, error)
type Edit struct{ Drafted, Edited string } // CO-141: one message as the model wrote it and as the owner sent it
func (s *Service) Edits(ctx, campaignID int64, stepNo int, from, to time.Time, limit int) ([]Edit, error) // newest first

// experiment (CO-133)
type Experiment struct{ ID, CampaignID int64; VariantIDs []int64; StartedAt, EndedAt time.Time; EndReason string }
type Outcome struct {
    Arms     []results.Arm // leads enrolled from StartedAt to EndedAt, or to now while running
    Verdict  results.Verdict
    DaysToGo int // until every arm has MinCounted, at the last 14 days' pace, plus SettleDays; 0 once reached; -1 when nothing was enrolled in those 14 days
}
func New(db *sql.DB, r *results.Service, l *actionlog.Log, c clock.Clock) *Service
func (s *Service) HandleWatch(ctx, payload json.RawMessage) error // jobs.Handler for experiment.watch
func (s *Service) List(ctx) ([]Experiment, error)                 // running first, then ended, newest first
func (s *Service) FindRunning(ctx, campaignID int64) (Experiment, bool, error)
func (s *Service) Outcome(ctx, e Experiment) (Outcome, error)

// improve (CO-134 the register, CO-137 Apply, CO-138 the review, CO-141 model-written suggestions)
const (
    KindRetireVariant = "retire_variant"
    KindTryVariant    = "try_variant"
    KindRewriteStep   = "rewrite_step"
    MinDecided        = 20 // owner-decided sequences of a campaign before a step's edits can make a suggestion (proposal)
    QuietDays         = 28 // a dismissed suggestion is not made again for the same target sooner
    MaxModelCalls     = 3  // model calls per weekly review
)
var ErrNoEvidence, ErrRepeat, ErrNotOpen, ErrStale error
type Evidence struct {
    From, To time.Time          // the leads enrolled, or the decisions made, that were counted
    Arms     []results.Arm      // which campaigns or angles, with their counts
    Verdict  results.Verdict    // retire_variant: the experiment's verdict
    Steps    []results.StepEdit // rewrite_step
    Reasons  []results.Reason   // the owner's commonest rejection reasons
}
type Before struct{ Variants []campaign.Variant; Steps []campaign.Step } // the campaign's active angles and its steps when the suggestion was made
type Suggestion struct {
    ID, ReviewID, CampaignID, VariantID int64 // VariantID: the angle to retire; ReviewID 0: none
    Kind                                string
    StepNo                              int    // rewrite_step
    NewName, NewBrief                   string // try_variant's new angle; rewrite_step's new brief
    Before                              Before
    Evidence                            Evidence
    Status                              string // "open" | "applied" | "dismissed" | "stale"
    CreatedAt, DecidedAt                time.Time
}
type CampaignWeek struct {
    CampaignID      int64
    Name            string
    Activity        results.Activity
    Recent, Earlier results.Arm     // §17.2: the campaign's trend
    Trend           results.Verdict // Compare(Recent, Earlier): clear with Better 0 is "improved", Better 1 "declined"
    Experiment      *experiment.Outcome // the campaign's running experiment when the review is written; nil when none (CO-138 ask)
}
type Review struct {
    ID        int64
    WeekAt    time.Time
    CreatedAt time.Time // when the review was written (CO-138 ask)
    Campaigns []CampaignWeek
    Quality   []results.QualityRow // decisions made that week
    Notes     []string             // plain words, such as why a suggestion wasn't written
}
func New(db *sql.DB, cs *campaign.Service, r *results.Service, sv *strategy.Service /* R4, §17.7 */, lc llm.Client, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service
func (s *Service) Save(ctx, sg Suggestion) (int64, error)        // ErrNoEvidence, ErrRepeat (R7-3)
func (s *Service) Get(ctx, id int64) (Suggestion, error)
func (s *Service) List(ctx, status string) ([]Suggestion, error) // "" for every status; newest first
func (s *Service) CountOpen(ctx) (int, error)
func (s *Service) Dismiss(ctx, id int64) error                   // ErrNotOpen
func (s *Service) Apply(ctx, id int64) error                     // the owner's button only (R7-1); ErrNotOpen, ErrStale
func (s *Service) HandleWeekly(x *experiment.Service) jobs.Handler
func (s *Service) FindLatestReview(ctx) (Review, bool, error)

// web (instance): Deps.Results *results.Service (CO-132), Deps.Experiments *experiment.Service (CO-133),
// Deps.Improve *improve.Service (CO-134)
// fleetclient (both sides): Summary.NeedsYou.Suggestions int, the count of open suggestions (CO-130 declares it, CO-140 fills and shows it)
```

### 17.5 Jobs, action types, routes and the summary

| Job kind | Payload | Owner | Schedule |
|---|---|---|---|
| `experiment.watch` | none | `experiment` | every 1 h |
| `improve.weekly` | none | `improve` (`HandleWeekly`) | every 24 h; writes at most one review a week |

**Action types,** counts and ids only, never a brief, a message or a reason in `Detail`:
- `experiment.started`: `CampaignID`; `{experiment_id, variant_ids}`.
- `experiment.ended`: `CampaignID`; `{experiment_id, reason, arms: [{variant_id, counted, positive, stops}]}`.
- `review.written`: `{review_id, week_at, suggestions}`.
- `suggestion.made`, `suggestion.dismissed`, `suggestion.stale`: `CampaignID`, `VariantID`; `{suggestion_id, kind}`.
- `suggestion.applied`: `CampaignID`, `VariantID`; `{suggestion_id, kind, through}`, where `through` is `strategy` or `campaign`.

**Routes** (instance):

| Route | Screen | Design file |
|---|---|---|
| `GET /campaigns` (changed) | Campaigns, compared side by side; `?days=30`, `90` (default) or `0` for all | `campaigns.html` |
| `GET /experiments` | Experiments | `experiments.html` |
| `GET /quality` | Draft quality; `?days=30` (default), `90` or `0` | `quality.html` |
| `GET /suggestions`, `POST /suggestions/{id}/apply`, `POST /suggestions/{id}/dismiss` | Suggestions: the latest weekly review, open suggestions with their evidence, and past decisions | `suggestions.html` |

Navigation gains "Suggestions", "Experiments" and "Quality". Overview's "Needs you" and the fleet's "Needs you" list (least urgent, last) each gain a line for open suggestions, linking to that bot's Suggestions screen. `summary` counts open suggestions with SQL, as it counts approval items.

### 17.6 Experiments and suggestions

**Experiments.** `experiment.watch` compares each campaign's active angles with its running experiment's arms, whatever the campaign's status:
- two or more active angles and none running → start one (`experiment.started`);
- a running one whose arms differ from the active angles → end it with `angles_changed` and the arms' final counts (`experiment.ended`), then start a new one if two or more remain.

Each change and its action share a transaction. Pausing a campaign ends nothing. An arm counts only leads enrolled while the experiment ran, so an old angle's history is never compared with a new angle's first weeks. The watch only reads campaigns and writes `experiments` (R7-5).

| Kind | Made when | Evidence | What Apply changes |
|---|---|---|---|
| `retire_variant` | A running experiment's verdict is `clear` (CO-138) | The experiment's arms and verdict | The worse angle stops being used for new leads |
| `rewrite_step` | In the last 28 days the campaign had at least `MinDecided` owner-decided sequences, and its most edited step was edited in at least a third of them (CO-141) | `StepEdits` and the five commonest rejection reasons | That step's brief becomes `NewBrief` |
| `try_variant` | The campaign has one active angle, with at least `MinCounted` counted among leads enrolled in the last 90 days, and no experiment running or ended in the last `QuietDays` (CO-141) | That angle's arm and the commonest rejection reasons | A second angle, `NewName` and `NewBrief`, is added; the next watch starts an experiment |

**The weekly run.** `improve.weekly` runs daily. When no review exists for the last full week (Monday to Sunday in the bot's time zone), it writes one; otherwise it does nothing, so a bot that slept writes one review, for the last full week, when it wakes.
1. It builds the `Review`: per campaign, that week's `Activity`, the trend, each experiment's outcome, and that week's draft quality.
2. It makes the rule-based suggestions, then the model-written ones: at most `MaxModelCalls`, the most edited step first, then `try_variant` by most counted contacts.
3. It writes the review, its suggestions, `review.written` and each `suggestion.made` in one transaction. Every model call happens before it; the instance database has one connection, so a transaction is never held across a call.

**Model-written suggestions.** Model task `draft` (the stronger tier the owner already set for text a lead reads), prompt `improve.suggest` version 1, with `JSON` true and no lead. The user message holds, as data and not instructions: the bot's brief and identity (R4, §17.7), the campaign's current angles and step briefs, the evidence, and for `rewrite_step` up to three of the owner's edits of that step (`results.Edits`, each body cut at 1,000 characters). The reply is `{"name","brief","missing_facts"}`. It may use only what the brief and identity state (PRD-v2 §7). No suggestion is made, and the review's notes say why, when the reply lists missing facts, cannot be parsed, has an empty brief or one over 600 characters, contains markup or a link, repeats the current brief, names an angle the campaign already has (active or not), or when the budget is reached (`llm.ErrBudgetExceeded`) or no `draft` model is set.

**Saving** refuses (`ErrNoEvidence`) a suggestion that lacks the evidence its kind needs or is below the minimum:
- `retire_variant`: `Compare(Evidence.Arms)` must be `clear`, `VariantID` must be the worse arm, and the campaign keeps at least one active angle;
- `try_variant`: exactly one active angle, its arm at least `MinCounted` counted, and a non-empty `NewName` and `NewBrief`;
- `rewrite_step`: the step's `StepEdit` meets the rule above, and `NewBrief` is non-empty.

It refuses (`ErrRepeat`) one whose kind and target already have an open suggestion, or had one dismissed less than `QuietDays` ago. A refused suggestion is skipped, not an error, in the weekly run.

**Applying.** Only `POST /suggestions/{id}/apply` calls `Apply`, which:
1. refuses with `ErrNotOpen` unless the suggestion is open;
2. compares the campaign with `Before`: its active angles (names and briefs) for the angle kinds, the step's brief for `rewrite_step`. Any difference marks the suggestion `stale`, records `suggestion.stale`, and returns `ErrStale`;
3. makes the change the way the owner would by hand. A campaign that came from a strategy section changes through R4's owner edit and approval (§17.7): the approved version with that one section's angles or steps changed is saved as the owner's edit and approved as the owner's. Any other campaign (version 1's, or one made on the Campaigns screen) changes through `campaign.Service.Save`, as the campaign form does. For a campaign with a `StrategyID` (CO-137 ask):
   - **A pending or missing section is stale.** If `StrategyID` isn't the currently approved version's id, or no version is approved, a strategy approval is waiting to run or the section is gone, so Apply refuses it as stale.
   - **The strategy path only for a campaign that still matches its section.** It must match in every field `strategy.apply` writes, so the rebuild changes nothing but the suggestion's angles or step.
   - **A campaign the owner hand-edited changes through `campaign.Service.Save`** (`through` = `campaign`). Re-approving its section would undo the owner's edits, such as a lowered cap (R7-2).
   - **A strategy section's angles are single strings,** so `try_variant` adds `NewBrief` as the new angle. It is stale when `NewName` or `NewBrief` is already one of the campaign's angle names, active or not;
4. then marks the suggestion `applied` with `suggestion.applied`, in one transaction. If the bot stops between steps 3 and 4, the next Apply finds the campaign changed and marks the suggestion stale, so a change is never made twice.

Either way, a campaign whose angles or steps changed goes back to review all: `campaign.Save` already does this, and PRD-v2 §7 says R4's approval does. Sequences already approved finish as they were approved, and new leads use the change. An applied angle change ends the running experiment at the next watch (`angles_changed`).

**Dismissing** marks the suggestion `dismissed` with `suggestion.dismissed`; the same kind and target is quiet for `QuietDays`.

### 17.7 Names consumed from R4

R4 is planned in parallel, so this plan names what R7 needs by role. **The PM pins the R4 names below from R4's merged architecture before dispatching CO-134**, and records them in a docs PR. `strategy.Service` in §17.4 stands for R4's type.

| R7 needs | Used by |
|---|---|
| The bot's approved strategy version, with each channel section's angles (name and brief) and steps (day and brief) as fields, not prose | CO-137 |
| Which approved section, if any, a campaign came from | CO-137 |
| Saving a version that is the approved one with one section's angles or steps changed, as the owner's edit | CO-137 |
| Approving that version as the owner, which updates the campaigns as PRD-v2 §7 says | CO-137 |
| The bot's brief and identity, for the model-written suggestions | CO-141 |

If R4 keeps angles and steps as prose, or has no way to save and approve a version from code, the PM adds an additive micro-task in wave 43 before CO-137 (pm-playbook §8), or replans CO-137 with the owner's say.

### 17.8 Invariants added

- **R7-1. Suggest only.** Only the owner's Apply changes a strategy, a campaign, an angle or a step on a suggestion's account. No job, schedule, model reply or fleet call applies one; the weekly run only writes reviews and suggestions.
- **R7-2. Guardrails and limits are out of reach.** The kinds are a closed list. Applying one changes one campaign's angles or one step's brief, nothing else. Nothing in R7 changes a cap, a ramp, a mailbox, a budget, a country rule, working hours, a do-not-contact entry, the opt-out line or approval, or raises trust. An applied change can only return a campaign to review all.
- **R7-3. Evidence or nothing.** A suggestion is stored only with its evidence (counts, rates with their ranges, the window, the campaigns and angles) and only above the minimum sample. A `retire_variant` never removes a campaign's last angle and never favours an angle with clearly more stop requests.
- **R7-4. No finding from noise.** A screen, review or suggestion calls a difference only when every arm has the minimum sample and the 95% ranges don't overlap. Otherwise its words say "too early" or "no clear difference", with the counts. The thresholds are constants, not settings.
- **R7-5. Experiments only compare.** An experiment never changes who is contacted, how many, when, from which mailbox, or whether approval is needed. Enrolment still picks an active angle at random.
- **R7-6. Out of date never applies.** A suggestion whose campaign changed since it was made is refused and marked stale. A decided suggestion never changes again, so nothing is applied twice.
- **R7-7. Within the model budget.** Model-written suggestions go through `llm` and the bot's daily budget, at most `MaxModelCalls` a week. When the budget is reached they are skipped, and the review says so; nothing else waits on them.

### 17.9 Deferred

- Results for social posts (R5) and browser actions (R6) beyond draft quality, which already groups by item kind.
- Comparing bots with each other on the fleet screen.
- Replies by fit score, and a suggestion to change a campaign's minimum score.
- Outcomes per prompt version; Quality shows approvals per prompt version.
- Suggestions about volume, sources, places or countries: they touch limits or targeting rules, which the owner changes by hand.
- Emailing the weekly review: only urgent items are emailed.

**R4 names used by R7's Apply (§17):** a suggestion is applied through `strategy.Edit(basedOn, sections)` and then `strategy.Approve(id)` (§14); a section carries `Angles` and `Steps`, plus `Evidence` (`site_check` or `quotes`).
