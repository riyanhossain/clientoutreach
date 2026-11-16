# Architecture — the fleet (version 2)

This document is the **authoritative source of names** for everything around the bots: the fleet service, the containers, the interfaces between a bot and the fleet, and the fleet's own database. What happens inside one bot is still [architecture.md](./architecture.md). What the fleet is for is [PRD-v2.md](./PRD-v2.md).

If a task file and this document disagree, this document wins; tell the coordinator.

## 1. Shape

```
 Mac (Docker Compose)                                          rented server
 ┌───────────────────────────────────────────────────────┐     ┌──────────────┐
 │  fleet  ── main screen 127.0.0.1:7878                  │     │ mail server  │
 │    │       shared lists, bot register, resource samples│     │ (R3)         │
 │    │ internal API :7870          Docker Engine API     │     └──────▲───────┘
 │    ▼                                  ▲                │            │ SMTP/IMAP
 │  bot-1 … bot-5   each: the version 1 service,          │────────────┘
 │    own database, own secrets, 127.0.0.1:7801…7805      │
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
| `OUTREACH_FLEET_TOKEN` | both | Shared bearer token for calls between fleet and instances | unset |
| `OUTREACH_FLEET_ADDR` | fleet | Main screen | `127.0.0.1:7878` |
| `OUTREACH_FLEET_API_ADDR` | fleet | Internal API, reachable only on the Compose network | `0.0.0.0:7870` |
| `OUTREACH_FLEET_PUBLIC_URL` | instance | The fleet's main screen as the owner's browser reaches it, for the "All bots" link | `http://127.0.0.1:7878/` |
| `OUTREACH_FLEET_DATA_DIR` | fleet | Where `fleet.db` lives | `/data` |
| `DOCKER_HOST` | fleet | The Docker Engine API, through `docker-proxy` | `tcp://docker-proxy:2375` |
| `TZ` | both | The owner's timezone. In a container, "Local" would otherwise mean UTC. | unset |

**Standalone mode.** An instance with no `OUTREACH_FLEET_URL` behaves exactly as version 1. Every fleet feature in an instance is switched on by that variable.

**Ports on the Mac**, all bound to `127.0.0.1` only: the fleet on `7878`; bot *n* on `7800 + n`. Inside its container every instance listens on `7878`.

## 3. Containers

| Service | Image | Volume | Label `outreach.role` |
|---|---|---|---|
| `fleet` | the product image, command `outreach fleet` | `fleet-data` at `/data` | `fleet` |
| `bot-1` … `bot-5` | the product image, command `outreach serve` | `bot-N-data` at `/data` | `bot` (and `outreach.slot=N`) |
| `docker-proxy` | a socket proxy limited to listing, inspecting, reading stats, starting, stopping and restarting containers | none | `service` |

- One image, built from the repository's `Dockerfile`: a static Go binary on a minimal base with time-zone data and CA certificates, running as a non-root user.
- All five bot containers are defined. The fleet stops the containers of empty slots and starts one when a bot is created in its slot.
- Each bot's secrets file is mounted read-only from `./secrets/bot-N.env` on the Mac to the path in `OUTREACH_SECRETS`.
- Every service restarts unless stopped.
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

A fleet package never opens an instance database, and no instance package imports `fleet`. `fleetclient` is the only package both sides import.

### 4.1 Exported interfaces

```go
// fleetclient (imported by instances and by fleet)
type Goal string // "book_calls" | "get_signups" | "grow_audience"
type Suppression struct{ Slot int; Kind /* "email"|"domain" */, Value, Reason string }
type CheckRequest struct{ Slot int; To, Domain, Name, Country string }
type CheckResult struct{ Allowed bool; Reason /* ""|"suppressed"|"held" */ string; HolderSlot int }
type Claim struct{ Slot int; Email, Domain string; At time.Time; Replied bool }
type Summary struct{ /* §7 */ }
type Configure struct{ Name string; Goal Goal; Identity settings.OwnerProfile; BudgetMicros int64; Countries []string }
var ErrUnreachable error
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
func Open(ctx, path string) (*Store, error) // applies fleet migrations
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

// summary
func New(db *sql.DB, st *settings.Store, g *safety.Guard, c clock.Clock) *Service
func (s *Service) Now(ctx) (fleetclient.Summary, error)
```

## 5. The fleet database

Same conventions as architecture §4: integer keys, times in UTC milliseconds ending `_at`, money in millionths of a dollar ending `_micros`, JSON as text ending `_json`.

| Table | Columns |
|---|---|
| `bots` | `slot` PK (1–5), `slug` UNIQUE, `name`, `goal`, `brief`, `container`, `port`, `budget_micros`, `created_at`, `archived_at` NULL |
| `suppressions` | `id`, `kind` (`email`,`domain`), `value` (normalised), `reason`, `slot`, `created_at`. UNIQUE `(kind, value)`. No UPDATE or DELETE, enforced by triggers. |
| `contacts` | `id`, `kind` (`email`,`domain`), `value` (normalised), `holder_slot`, `first_at`, `last_at`, `replied`. UNIQUE `(kind, value)`. |
| `samples` | `at`, `container`, `cpu_milli`, `mem_bytes`, `rx_bytes`, `tx_bytes`. Index `(container, at)`. Kept 7 days. |
| `events` | `id`, `at`, `kind`, `slot` NULL, `detail_json`. Append-only. |

Event kinds: `bot.created`, `bot.updated`, `bot.started`, `bot.stopped`, `bot.archived`, `suppression.added`, `contact.claimed`, `send.refused`, `instance.unreachable`, `instance.reachable`.

## 6. Fleet internal API (instances call the fleet)

Every request carries `Authorization: Bearer <OUTREACH_FLEET_TOKEN>`. A missing or wrong token is 401. Bodies are JSON.

| Call | Body | Answer |
|---|---|---|
| `POST /api/v1/check` | `CheckRequest` | `CheckResult` |
| `POST /api/v1/suppressions` | `Suppression` | 204; 422 for a free-mail domain |
| `POST /api/v1/contacts` | `Claim` | `CheckResult`: `Allowed` false with `Reason` `held` when another slot holds it |

**Check rules**, first match wins:

1. `To`, or the domain of `To` when it is not a free-mail domain, is on the shared do-not-contact list → `suppressed`.
2. `To` or `Domain` is in the contact register, held by another slot, and that holder's lead replied or its `last_at` is under 30 days ago → `held`, with `HolderSlot`.
3. Otherwise allowed.

**Claim rules.** A claim by the current holder updates `last_at` and may set `replied`. A claim on a free value, or on one whose holder's 30 days have passed without a reply, makes the caller the holder. `replied` never goes back to false.

## 7. Instance API (the fleet calls an instance)

Served by the instance under `/fleet/v1/`, only when `OUTREACH_FLEET_TOKEN` is set, with the same bearer token. These paths skip the loopback-host rule (the fleet reaches an instance by its container name); every other path keeps it.

| Call | Purpose |
|---|---|
| `GET /fleet/v1/summary` | `Summary`, below |
| `POST /fleet/v1/configure` | `Configure`: sets the bot's name and goal, its identity (version 1's owner profile), its daily budget and its countries |
| `POST /fleet/v1/pause`, `POST /fleet/v1/resume` | Sets the instance's `paused` setting |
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
}
```

A summary carries counts and money only. It never carries a lead's name, an address or message text.

A bot whose container is not running has state `stopped` on the fleet screen; that state is the fleet's, read from Docker, not the instance's.

## 8. Instance settings added

| Key | Type | Default |
|---|---|---|
| `bot_name` | string | empty |
| `bot_goal` | `fleetclient.Goal` | `book_calls` |
| `fleet_suppression_cursor` | id of the last local suppression sent to the fleet | `0` |

The goal changes what the last pipeline stage is called on screen: "Call booked" for `book_calls`, "Signed up" for `get_signups`. With `grow_audience`, the email channel cannot be turned on.

## 9. How a send changes

Architecture §9 invariant 1 gains one step. With a fleet configured, `safety.Guard.Authorize` calls `fleetclient.Check` after the local do-not-contact check and before the country check:

- not allowed → the send is blocked with reason `fleet_suppressed` or `fleet_held`; `fleet_suppressed` also adds the address to the local list;
- the fleet cannot be reached → blocked with reason `fleet_unreachable` and a retry time five minutes on. **A bot never sends without the fleet's answer.**

After a send is confirmed, the instance claims the address and the lead's domain. When a reply arrives, it claims again with `Replied` true.

`Guard.Suppress` also sends email and domain entries to the fleet. Entries made while the fleet was down, and every entry that existed before the instance joined a fleet, are sent at start and every five minutes, in id order from `fleet_suppression_cursor`.

## 10. Invariants added

These join architecture §9.

9. **Ask the fleet first.** With a fleet configured, no message is sent without an allowed answer from `POST /api/v1/check` for that message.
10. **Shared lists only grow.** Nothing deletes or edits a shared do-not-contact entry.
11. **Bots are strangers.** A bot's database, secrets and network identity are never read by another bot; the fleet reads counts only.
12. **The fleet controls containers through the proxy only**, and only containers carrying an `outreach.role` label.
13. **Everything still binds to the Mac itself.** Published ports are on `127.0.0.1`; the internal API is not published at all.

## 11. Fleet screens

Served by `fleet/web` on `OUTREACH_FLEET_ADDR`, with the same origin rule as an instance's dashboard and the same embedded stylesheet. The designs are in [`design/`](../design/README.md).

| Route | Screen | Design file |
|---|---|---|
| `GET /` | Fleet | `fleet.html` |
| `GET /bots/{slot}` | One bot | `fleet-bot.html` |
| `GET /bots/new`, `POST /bots` | New bot | `fleet-new-bot.html` |
| `POST /bots/{slot}/{pause,resume,start,stop}` | Bot controls | buttons on the two screens above |
| `POST /pause-all`, `POST /resume-all` | Pause or resume sending on every bot | button on Fleet |
| `GET /needs-you` | Everything waiting on the owner, across bots | the "Needs you" card, as a full list |
| `GET /resources` | CPU, memory and network per container over 24 hours and 7 days | the "Containers" card with a chart per container |

"Open its dashboard" links to the bot's own address, `http://127.0.0.1:780N/`. An instance in a fleet shows its bot's name under the product mark and an "All bots" link to the fleet's address.

## 12. Upgrading from version 1

1. Stop and remove the launchd service (`outreach service uninstall`).
2. Copy the version 1 data directory into the `bot-1-data` volume and its `secrets.env` to `./secrets/bot-1.env`.
3. Start the stack. Bot 1 opens the copied database unchanged, sends its do-not-contact entries to the fleet, and appears on the fleet screen.

The launchd path stays in the code for standalone use; the fleet does not use it.
