# Architecture — the fleet (version 2)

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
- **Refusals that name the server.** A refusal that names `mail_server.IPv4`, or a blocklist listing of it, pauses every own_server mailbox (`PauseServer`) and is reported to the fleet. An unknown or refused lookup answer pauses nothing; it is shown.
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
