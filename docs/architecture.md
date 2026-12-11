# Architecture — Client Outreach Bot

This document is the **authoritative source of names**: packages, exported functions, tables, columns, job kinds, action types, settings keys and routes. Task files refer to it by section. If a task file and this document disagree, this document wins; tell the coordinator.

What the product does and why is in [PRD.md](./PRD.md). This document covers releases R0 (Foundation) and R1 (Email outreach). Later releases extend it.

## 1. Shape

One Go program, `outreach`, runs on the owner's Mac. `outreach serve` starts three things in one process:

1. the **job runner**, which executes queued and recurring jobs (hunting, checking, scoring, drafting, sending, polling the mailbox);
2. the **web dashboard**, an HTTP server bound to `127.0.0.1` only;
3. the **uptime recorder**.

All state lives in one SQLite file. All model calls go to OpenRouter. Nothing else is contacted except the public sites being checked, the open map data API, and the owner's mail server.

```
            ┌──────────── outreach serve ────────────┐
 sources ──▶│ jobs ─▶ leads ─▶ scoring ─▶ campaign   │
 (osm,      │                    │          │        │
  sitecheck)│                    ▼          ▼        │──▶ SMTP / IMAP (alias mailbox)
            │   inbox ◀── channel/email ◀─ sequence  │──▶ OpenRouter
            │     │            ▲              ▲      │
            │     ▼            │              │      │
            │  approval ───────┴── safety.Guard      │
            │                                        │
            │  actionlog ◀── every package writes    │
            │  web (dashboard) ── reads everything   │
            └──────────────── SQLite ────────────────┘
```

## 2. Runtime

| Item | Value |
|---|---|
| Module path | `github.com/riyanhossain/clientoutreach` |
| Binary | `outreach`, built from `cmd/outreach` |
| Commands | `outreach serve`, `outreach version`, `outreach service install`, `outreach service uninstall`, `outreach service status` |
| Data directory | `$OUTREACH_DATA_DIR`, default `~/Library/Application Support/Outreach` |
| Database | `<data dir>/outreach.db` (SQLite, WAL mode, foreign keys on) |
| Secrets | `<data dir>/secrets.env`, file mode `0600`, never in the database or git |
| Listen address | `$OUTREACH_ADDR`, default `127.0.0.1:7878`. Binding to a non-loopback address is refused. |
| Logs | JSON lines through `log/slog` to stderr; launchd writes them to `<data dir>/logs/` |

Secrets file keys: `OPENROUTER_API_KEY`, `EMAIL_ADDRESS` (the alias the bot sends from and reads for), `EMAIL_LOGIN` (the Gmail account that owns the alias), `EMAIL_APP_PASSWORD`, `IMAP_ADDR` (default `imap.gmail.com:993`), `SMTP_ADDR` (default `smtp.gmail.com:587`).

## 3. Packages

Everything is under `internal/`. A package may import packages listed above it in this table, never below.

| Package | Responsibility |
|---|---|
| `config` | Data directory, listen address, secrets file |
| `clock` | `Clock` interface with real and fake implementations |
| `store` | Open the database, run migrations, transaction helper, test database |
| `actionlog` | The append-only action log |
| `settings` | Typed settings, owner profile, countries |
| `jobs` | Durable job queue, retries, recurring schedules |
| `llm` | OpenRouter client, per-task model choice, call log, daily budget |
| `notify` | Alerts table and desktop notifications |
| `leads` | Leads, identities, de-duplication, pipeline stages, CSV import |
| `message` | The `messages` table, the fixed email footer, and the rules a drafted body must pass |
| `safety` | Do-not-contact list, caps, pacing, pause, send ledger |
| `sources/osm` | Businesses from open map data |
| `sitecheck` | Public site check and published contact addresses |
| `scoring` | Fit score and reason |
| `campaign` | Campaigns, sequence steps, variants, enrolment |
| `approval` | Approval queue and decisions |
| `drafting` | Drafts written from briefs, findings and the owner profile |
| `channel` | Channel interfaces |
| `channel/email` | SMTP sending and IMAP reading for the alias |
| `sequence` | Scheduling and sending approved steps |
| `inbox` | Reading, matching and classifying replies |
| `web` | Dashboard server, templates, static files |
| `service` | launchd install, uninstall, status |
| `app` | Builds every package and starts them (`wire.go`) |

**Shared registry files.** Any task may append to these, and only append: `go.mod`, `go.sum`, `internal/app/wire.go` (constructing a package and registering its job handlers and schedules), `internal/web/routes.go` (the `Deps` struct and the route table), `internal/web/nav.go` (navigation entries). In `wire.go`, the `web.New` line is the last line of `build`; append new constructors above it (moved there once by CO-022, PM decision 2026-11-16).

### 3.1 Exported interfaces

Signatures are exact. `ctx` is always `context.Context`. Optional numeric references use `0` for "none" and are stored as `NULL`.

```go
// config
type Config struct{ DataDir, DBPath, SecretsPath, Addr string }
func Load() (Config, error)
type Secrets struct{ OpenRouterAPIKey, EmailAddress, EmailLogin, EmailAppPassword, IMAPAddr, SMTPAddr string }
func LoadSecrets(path string) (Secrets, error) // missing file is not an error; missing keys are empty

// clock
type Clock interface{ Now() time.Time }
type Real struct{}
type Fake struct{ /* ... */ }
func NewFake(t time.Time) *Fake
func (f *Fake) Advance(d time.Duration)

// store
func Open(ctx, path string) (*sql.DB, error) // applies pending migrations
func InTx(ctx, db *sql.DB, fn func(tx *sql.Tx) error) error
// The pool has one connection (CO-002): inside fn use only tx; touching db there deadlocks.
// Tables are STRICT: bind JSON as a Go string (not []byte) and times as store.Ms.
func Ms(t time.Time) int64          // UTC unix milliseconds
func FromMs(ms int64) time.Time
// store/storetest
func New(t *testing.T) *sql.DB       // migrated database in t.TempDir()

// actionlog
type Result string // "success" | "failed" | "skipped"
type Entry struct {
    ID                            int64
    At                            time.Time
    Type, Channel                 string
    CampaignID, LeadID, VariantID int64
    PromptID                      string
    PromptVersion                 int
    Model                         string
    Result                        Result
    Reason                        string
    Duration                      time.Duration
    CostMicros                    int64
    Detail                        map[string]any
}
type Filter struct{ Types []string; Channel string; LeadID, CampaignID int64; Since, Until time.Time; Limit, Offset int }
func New(db *sql.DB, c clock.Clock) *Log
func (l *Log) Record(ctx, e Entry) (int64, error)
func (l *Log) RecordTx(ctx, tx *sql.Tx, e Entry) (int64, error)
func (l *Log) List(ctx, f Filter) ([]Entry, error)
func (l *Log) CountByType(ctx, f Filter) (map[string]int, error)

// settings
type EmailMode string // "on" | "published_only" | "companies_only" | "off"
type Country struct{ Code, Name string; Tier int; EmailMode EmailMode; VerifiedAt time.Time; Note string }
type Cap struct{ Channel, Action string; PerDay int }
type WorkingHours struct{ Timezone string; StartHour, EndHour int; Weekdays []time.Weekday }
type OwnerProfile struct {
    Name, BusinessName, BusinessAddress, BookingURL string
    Services, Technologies                        []string
    Portfolio                                     []PortfolioItem // Title, URL, Summary
    PriceRanges                                   []PriceRange    // Service, From, To, Currency
    Availability                                  string
    ToneExamples                                  []string
}
func New(db *sql.DB) *Store
func (s *Store) WithTx(tx *sql.Tx) *Store // same methods, run on tx: pairs a change with its settings.changed row (CO-028)
func (s *Store) Get(ctx, key string, dest any) error // decodes the stored JSON, or the default from §7
func (s *Store) Set(ctx, key string, value any) error
func (s *Store) Profile(ctx) (OwnerProfile, error)
func (s *Store) SetProfile(ctx, p OwnerProfile) error
func (s *Store) Countries(ctx) ([]Country, error)
func (s *Store) Country(ctx, code string) (Country, bool, error)
func (s *Store) SetCountryEmailMode(ctx, code string, m EmailMode, note string) error
func (s *Store) SeedCountries(ctx) error // inserts missing rows only
func (s *Store) Paused(ctx) (bool, error)
func (s *Store) WorkingHours(ctx) (WorkingHours, error)
func (s *Store) CapFor(ctx, channel, action string) (int, error)
func (s *Store) AutoMode(ctx, channel, action string) (bool, error)
func (s *Store) ModelFor(ctx, task string) (string, error) // ErrNoModel when unset
func (s *Store) DailyBudgetMicros(ctx) (int64, error)

// jobs
type Handler func(ctx context.Context, payload json.RawMessage) error
type Option func(*enqueueOptions) // RunAt(t), DedupeKey(k), MaxAttempts(n)
func New(db *sql.DB, c clock.Clock, l *actionlog.Log) *Queue
func (q *Queue) Register(kind string, h Handler)
func (q *Queue) Enqueue(ctx, kind string, payload any, opts ...Option) (int64, error)
func (q *Queue) EnqueueTx(ctx, tx *sql.Tx, kind string, payload any, opts ...Option) (int64, error)
func (q *Queue) Schedule(name, kind string, every time.Duration)
func (q *Queue) Run(ctx) error // blocks until ctx is cancelled
func (q *Queue) RunOnce(ctx) (int, error) // runs every due schedule and job once, synchronously; returns jobs run
func (q *Queue) Stats(ctx) (Stats, error)
func Permanent(err error) error // a handler returns this to skip retries

// llm
type Task string // "score" | "classify" | "extract" | "draft" | "reply" | "review"
type Request struct {
    Task          Task
    PromptID      string
    PromptVersion int
    System, User  string
    JSON          bool // ask for a JSON object reply
    MaxTokens     int
    LeadID        int64
}
type Response struct{ Text, Model string; InputTokens, OutputTokens int; CostMicros int64 }
type Client interface{ Complete(ctx, r Request) (Response, error) }
var ErrBudgetExceeded error
func NewOpenRouter(apiKey string, db *sql.DB, s *settings.Store, c clock.Clock, l *actionlog.Log) Client
func SpendSince(ctx, db *sql.DB, since time.Time) (int64, error)
// llm/llmtest
func NewFake(replies ...string) *Fake // implements Client; records requests

// notify
type Kind string // "hot_lead" | "channel_stopped" | "not_running" | "budget_reached" | "needs_review"
func New(db *sql.DB, c clock.Clock) *Notifier
func (n *Notifier) Alert(ctx, k Kind, title, body string, leadID int64) error // stores and shows a desktop notification

// leads
type Stage string // found qualified contacted replied positive call_booked won lost disqualified do_not_contact
type Lead struct {
    ID int64; Kind /* "business"|"person" */, Name, Website, Domain, Country, City, Segment string
    Stage Stage; Score int; ScoreReason, Source, SourceRef string; CreatedAt, UpdatedAt time.Time
}
type Identity struct{ ID, LeadID int64; Channel, Kind /* "email"|"handle"|"url" */, Value, Normalized string; Published bool }
type NewLead struct{ Kind, Name, Website, Country, City, Segment, Source, SourceRef string; Identities []Identity }
func New(db *sql.DB, l *actionlog.Log, c clock.Clock) *Service
func (s *Service) Upsert(ctx, n NewLead) (Lead, bool, error) // bool: created
func SourceRef(email, website string) string // normalised email, else website (host plus path on a shared platform); used by ImportCSV and the manual add
func (s *Service) Get(ctx, id int64) (Lead, error)
func (s *Service) List(ctx, f Filter) ([]Lead, error)
func (s *Service) Identities(ctx, leadID int64) ([]Identity, error)
func (s *Service) AddIdentity(ctx, i Identity) error
func (s *Service) FindByIdentity(ctx, channel, value string) (Lead, bool, error)
func (s *Service) SetStage(ctx, id int64, to Stage, cause string) error
func (s *Service) SetScore(ctx, id int64, score int, reason string) error
func (s *Service) ImportCSV(ctx, r io.Reader) (ImportResult, error)
func NormalizeEmail(s string) string
func NormalizeDomain(s string) string
func IsFreeMail(domain string) bool

// message
type Message struct {
    ID, LeadID, EnrollmentID      int64
    Channel, Direction            string
    StepNo                        int
    To, From, Subject, Body       string
    OriginalBody, Status          string
    ScheduledAt, SentAt           time.Time
    ExternalID, InReplyTo         string
    PromptID                      string
    PromptVersion                 int
    Model, Classification         string
    CreatedAt                     time.Time
}
func New(db *sql.DB, c clock.Clock) *Store
func (s *Store) Insert(ctx, m Message) (int64, error)
func (s *Store) InsertTx(ctx, tx *sql.Tx, m Message) (int64, error)
func (s *Store) Get(ctx, id int64) (Message, error)
func (s *Store) Update(ctx, m Message) error
func (s *Store) SetStatus(ctx, id int64, status string) error
func (s *Store) ListByLead(ctx, leadID int64) ([]Message, error)
func (s *Store) ListByEnrollment(ctx, enrollmentID int64) ([]Message, error)
func (s *Store) ListByStatus(ctx, status string, limit int) ([]Message, error)
func (s *Store) FindByExternalID(ctx, externalID string) (Message, bool, error)
func Footer(p settings.OwnerProfile) string
func Validate(body string, p settings.OwnerProfile, leadWebsite string) []string // problems; empty means acceptable

// safety
type Send struct{ Channel, Action string; LeadID, MessageID int64; MailboxID int64 /* with a pool, the email's mailbox */; To string }
type Decision struct{ Allowed bool; Reason string; RetryAt time.Time }
type Match string // "none" | "exact" | "possible"
type Suppression struct{ Kind /* "email"|"domain"|"lead"|"handle" */, Value, Reason string; LeadID, SourceMessageID int64 }
var ErrAlreadySent error
var ErrNotNow error // Begin re-checks the daily cap and a 90 s minimum gap inside its transaction (concurrent sends); with a pool, per mailbox, plus the server-wide ramp and a pause since Authorize
func New(db *sql.DB, s *settings.Store, l *actionlog.Log, n *notify.Notifier, c clock.Clock) *Guard
func WithPool(p *pool.Service) Option // email counted per mailbox (architecture-fleet §13, CO-055); without it, per channel as in version 1
func (g *Guard) MailboxCap(ctx, mailboxID int64, action string, at time.Time) (limit int, ramping bool, err error) // one mailbox's cap; no server-wide ramp
func (g *Guard) NextSlotFor(ctx, mailboxID int64, action string) (time.Time, error)                              // NextSlot counting one mailbox's sends
func (g *Guard) StopChannel(ctx, channel, reason string) error
func (g *Guard) ResumeChannel(ctx, channel string) error
func (g *Guard) ChannelState(ctx, channel string) (State, error) // see note below
func (g *Guard) Authorize(ctx, s Send) (Decision, error)
func (g *Guard) Begin(ctx, s Send) (int64, error)               // ledger intent row
func (g *Guard) Confirm(ctx, ledgerID int64, externalID string) error
func (g *Guard) Fail(ctx, ledgerID int64, reason string) error
func (g *Guard) Unresolved(ctx) ([]LedgerEntry, error)
func (g *Guard) Suppress(ctx, s Suppression) error
func (g *Guard) Suppressed(ctx, leadID int64, to string) (Match, error)
func (g *Guard) NextSlot(ctx, channel, action string) (time.Time, error)
func (g *Guard) EffectiveCap(ctx, channel, action string) (limit int, ramping bool, err error) // today's cap as Authorize and Begin enforce it; email/first_contact is min(ramp, CapFor) (CO-029); with a pool, email's is the sum over sendable mailboxes, own_server first contacts held to the server-wide ramp (CO-055)
// Note: safety is listed above channel, so ChannelState returns safety's own
// type State struct{ Status, Reason string; LastSuccess time.Time }, not channel.Health.

// sitecheck
type Finding struct{ Code, Detail string } // codes in §6.3
type Result struct{ FinalURL string; Status int; LoadMs int; Findings []Finding; Emails []string }
func New(hc *http.Client) *Checker
func (c *Checker) Check(ctx, rawURL string) (Result, error)

// campaign
type Campaign struct{ ID int64; Name, Segment, Source, Channel string; SourceConfig json.RawMessage; Countries []string; DailyCap, MinScore int; Status string /* "draft"|"active"|"paused" */ }
type Step struct{ ID, CampaignID int64; StepNo, OffsetDays int; Brief string }
type Variant struct{ ID, CampaignID int64; Name, Brief string; Active bool }
type Enrollment struct{ ID, LeadID, CampaignID, VariantID int64; Status, StopReason string }
// Enrollment.Status: "drafting" | "pending_approval" | "active" | "stopped" | "completed"
func New(db *sql.DB, st *settings.Store, ld *leads.Service, g *safety.Guard, l *actionlog.Log, c clock.Clock) *Service
func (s *Service) Save(ctx, c Campaign, steps []Step, variants []Variant) (Campaign, error)
func (s *Service) Get(ctx, id int64) (Campaign, []Step, []Variant, error)
func (s *Service) List(ctx) ([]Campaign, error)
func (s *Service) Enroll(ctx, leadID, campaignID int64) (Enrollment, error)
func (s *Service) Stop(ctx, enrollmentID int64, reason string) error
func (s *Service) StopForLead(ctx, leadID int64, reason string) error

// approval
type Item struct{ ID int64; Kind /* "sequence"|"reply" */ string; EnrollmentID, LeadID int64; Urgent bool; Status string; CreatedAt time.Time }
// Item.Status: "pending" | "approved" | "rejected" | "snoozed"
func New(db *sql.DB, st *settings.Store, l *actionlog.Log, c clock.Clock) *Service
func (s *Service) Submit(ctx, it Item, messageIDs []int64) (int64, error)
func (s *Service) SubmitTx(ctx, tx *sql.Tx, it Item, messageIDs []int64) (int64, error) // Submit inside the caller's transaction (CO-018, CO-021)
func (s *Service) Pending(ctx) ([]Item, error)
func (s *Service) Approve(ctx, itemID int64) error
func (s *Service) EditMessage(ctx, messageID int64, subject, body string) error
func (s *Service) Reject(ctx, itemID int64, reason string) error
func (s *Service) Snooze(ctx, itemID int64, until time.Time) error
// Approve sets the item's messages to "approved" and, for a "sequence" item, the enrolment to "active".
// Reject sets them to "rejected" and the enrolment to "stopped". These are the only writes approval makes
// to enrollments, done in SQL in the same transaction.
// sequence likewise sets an enrolment `completed` and moves message status conditionally (WHERE status = …) in SQL,
// so a concurrent campaign.Stop is never overwritten (CO-020). Approved messages with no enrolment are reply
// items' messages; sequence sends them with action `reply`.

// channel
type Health struct{ Status string /* "ok"|"stopped"|"disabled" */; Reason string; LastSuccess time.Time }
type Outbound struct{ MessageID int64; To, Subject, Body, InReplyTo, FromName string; References []string } // FromName: owner profile name at send time (CO-030)
type Inbound struct{ ExternalID, From, To, Subject, Body, InReplyTo string; References []string; ReceivedAt time.Time; Bounce, AutoReply, FromOwner bool }
var ErrNotSent error // wrapped by Send when the server definitely did not accept the message; any other error means "unknown"
type Channel interface{ Name() string; Health(ctx) Health }
type Sender interface{ Channel; Send(ctx, o Outbound) (externalID string, err error) }
type Fetcher interface{ Channel; Fetch(ctx, since time.Time) ([]Inbound, error) }
```

## 4. Database

Conventions: primary keys are `INTEGER PRIMARY KEY`. Times are `INTEGER` UTC unix milliseconds, with column names ending `_at`. Money is `INTEGER` millionths of a US dollar, with column names ending `_micros`. JSON is `TEXT` with column names ending `_json`. Booleans are `INTEGER` 0 or 1. The whole R0–R1 schema ships in the first migration; after that, migrations are append-only and one task at a time.

| Table | Columns |
|---|---|
| `settings` | `key` PK TEXT, `value_json`, `updated_at` |
| `countries` | `code` PK TEXT (ISO 3166-1 alpha-2), `name`, `tier`, `email_mode`, `verified_at` NULL, `note` |
| `uptime_spans` | `id`, `started_at`, `last_seen_at` |
| `actions` | `id`, `at`, `type`, `channel`, `campaign_id` NULL, `lead_id` NULL, `variant_id` NULL, `prompt_id`, `prompt_version`, `model`, `result`, `reason`, `duration_ms`, `cost_micros`, `detail_json`. Indexes on `at`, `(type, at)`, `(lead_id, at)`. No UPDATE or DELETE, enforced by triggers. |
| `jobs` | `id`, `kind`, `payload_json`, `status` (`queued`,`running`,`done`,`failed`,`dead`), `run_at`, `attempts`, `max_attempts`, `last_error`, `locked_at` NULL, `dedupe_key` NULL UNIQUE, `created_at`, `finished_at` NULL. Index on `(status, run_at)`. |
| `schedules` | `name` PK TEXT, `kind`, `every_ms`, `next_run_at`, `last_run_at` NULL |
| `llm_calls` | `id`, `at`, `task`, `model`, `prompt_id`, `prompt_version`, `input_tokens`, `output_tokens`, `cost_micros`, `duration_ms`, `lead_id` NULL, `status` (`ok`,`error`,`budget`), `error` |
| `alerts` | `id`, `at`, `kind`, `title`, `body`, `lead_id` NULL, `read_at` NULL |
| `leads` | `id`, `kind`, `name`, `website`, `domain`, `country`, `city`, `segment`, `stage`, `score` NULL, `score_reason`, `source`, `source_ref`, `created_at`, `updated_at`. UNIQUE `(source, source_ref)`. Index on `domain`, `stage`. |
| `lead_identities` | `id`, `lead_id` FK, `channel`, `kind`, `value`, `normalized`, `published`. UNIQUE `(channel, normalized)`. |
| `site_checks` | `id`, `lead_id` FK, `checked_at`, `final_url`, `status`, `load_ms`, `findings_json`, `emails_json` |
| `campaigns` | `id`, `name` UNIQUE, `segment`, `source`, `source_config_json`, `channel`, `countries_json`, `daily_cap`, `min_score`, `status`, `created_at`. For source `osm`, `source_config_json` is `{"areas":[{"country":"US","name":"Austin, Texas","osm_area_id":3600113314}],"categories":["amenity=dentist","amenity=restaurant"]}`. |
| `campaign_steps` | `id`, `campaign_id` FK, `step_no`, `offset_days`, `brief`. UNIQUE `(campaign_id, step_no)`. |
| `variants` | `id`, `campaign_id` FK, `name`, `brief`, `active`. UNIQUE `(campaign_id, name)`. |
| `enrollments` | `id`, `lead_id` FK, `campaign_id` FK, `variant_id` FK, `status`, `stop_reason`, `created_at`, `updated_at`. UNIQUE `(lead_id, campaign_id)`. |
| `messages` | `id`, `lead_id` FK, `enrollment_id` NULL, `channel`, `direction` (`out`,`in`), `step_no` NULL, `to_addr`, `from_addr`, `subject`, `body`, `original_body` NULL, `status`, `scheduled_at` NULL, `sent_at` NULL, `external_id`, `in_reply_to`, `prompt_id`, `prompt_version`, `model`, `classification`, `created_at`. Index on `external_id`, `(status, scheduled_at)`. |
| `approval_items` | `id`, `kind`, `enrollment_id` NULL, `lead_id` FK, `urgent`, `status`, `reject_reason`, `snoozed_until` NULL, `created_at`, `decided_at` NULL |
| `approval_messages` | `item_id` FK, `message_id` FK. PK `(item_id, message_id)`. |
| `suppressions` | `id`, `kind`, `value` (normalised), `reason`, `lead_id` NULL, `source_message_id` NULL, `created_at`. UNIQUE `(kind, value)`. No DELETE, enforced by trigger. |
| `send_ledger` | `id`, `message_id` UNIQUE FK, `channel`, `action`, `to_addr`, `intent_at`, `confirmed_at` NULL, `failed_at` NULL, `external_id`, `fail_reason` |
| `channel_state` | `channel` PK TEXT, `status`, `reason`, `last_success_at` NULL, `last_error`, `updated_at` |

`messages.status` values: outbound `draft`, `approved`, `rejected`, `scheduled`, `sending`, `sent`, `failed`, `cancelled`; inbound `received`.

## 5. Jobs and schedules

| Kind | Payload | Owner package | Schedule |
|---|---|---|---|
| `system.heartbeat` | none | `app` | every 1 min |
| `campaign.source` | none | `campaign` | every 24 h; enqueues one source job per area of each active campaign |
| `source.osm.fetch` | `{campaign_id, country, area, categories}` | `sources/osm` | by `campaign.source` |
| `sitecheck.run` | `{lead_id}` | `sitecheck` | on new Segment A lead |
| `lead.score` | `{lead_id}` | `scoring` | after a site check |
| `campaign.enroll` | `{campaign_id}` | `campaign` | every 1 h |
| `draft.sequence` | `{enrollment_id}` | `drafting` | on enrolment |
| `sequence.tick` | none | `sequence` | every 5 min |
| `message.send` | `{message_id}` | `sequence` | by `sequence.tick` |
| `inbox.poll` | none | `inbox` | every 5 min |
| `inbox.classify` | `{message_id}` | `inbox` | on new inbound message |
| `inbox.followup` | `{lead_id}` | `inbox` | once, `follow_up_not_now_days` after a `not_now` reply |
| `fleet.sync` | none | `safety` (`Guard.SyncFleet`) | at start and every 5 min, only when `OUTREACH_FLEET_URL` is set (architecture-fleet §9) |

A recurring schedule that was missed while the computer slept runs **once** on wake, not once per missed interval.

## 6. Vocabulary

### 6.1 Action types

`system.started`, `system.stopped`, `job.failed`, `job.dead`, `llm.call`, `lead.found`, `lead.merged`, `lead.stage_changed`, `lead.scored`, `sitecheck.done`, `enrollment.created`, `enrollment.stopped`, `draft.created`, `draft.escalated`, `approval.submitted`, `approval.approved`, `approval.edited`, `approval.rejected`, `approval.snoozed`, `send.blocked`, `send.attempted`, `send.succeeded`, `send.failed`, `reply.received`, `reply.classified`, `suppression.added`, `channel.stopped`, `channel.resumed`, `settings.changed`.

`lead.stage_changed` carries `{"from","to","cause"}` in `Detail`. `send.blocked` carries the guard's reason in `Reason`. The guard's reasons, in the order it checks them: `paused`, `channel_stopped`, `mailbox_paused`, `mailbox_not_ready`, `preflight_to_lead`, `suppressed`, `suppressed_possible`, `fleet_suppressed`, `fleet_held`, `fleet_unreachable`, `country_unknown`, `country_mode`, `cap_reached`, `server_cap`, `outside_hours`. The three `fleet_` reasons come only in a fleet (architecture-fleet §9). `mailbox_paused` (paused or removed), `mailbox_not_ready` (an own_server mailbox before its preflight), `preflight_to_lead` (a `preflight_test` to a lead's address or website domain) and `server_cap` (own_server first contacts have reached the server-wide ramp today; retried at the next local day's window) come only with a pool (architecture-fleet §13, CO-055).

### 6.2 Channels and actions

Channel names: `email` (R1); `linkedin`, `x`, `reddit`, `facebook`, `instagram` (later). Action names: `first_contact`, `follow_up`, `reply`, and later `comment`, `post`, `message`, `connect`. Email also has `preflight_test` (R3, architecture-fleet §13.3): the owner's test of a mailbox, sent only to an address that belongs to no lead and is not suppressed. It is outside the caps, ramps, gap, working hours and country rule, and limited to one per domain per hour. It has no lead, message or `send_ledger` row: `Begin` records `preflight.test_sent` and returns that action's id negated, which `Confirm` and `Fail` take to record the outcome.

### 6.3 Site-check finding codes

`unreachable`, `no_https`, `not_mobile`, `slow`, `broken_assets`, `outdated_year`, `outdated_platform`.

### 6.4 Reply classes

`interested`, `question`, `not_now`, `not_interested`, `stop`, `out_of_office`, `bounce`, `spam`, `other`.

## 7. Settings keys and defaults

| Key | Type | Default |
|---|---|---|
| `paused` | bool | `false` |
| `working_hours` | `WorkingHours` | `{"Timezone":"Local","StartHour":9,"EndHour":17,"Weekdays":[1,2,3,4,5]}` |
| `caps` | `[]Cap` | `email/first_contact` 20, `email/follow_up` 40, `email/reply` 40 |
| `email_ramp` | `{StartPerDay, EndPerDay, Days int}` | `{5, 20, 21}` |
| `ramp_started_at` | time, set at the first live send | unset |
| `llm_models` | `map[Task]string` | empty; the owner sets a model per task before the first call |
| `llm_daily_budget_micros` | int | `1000000` ($1.00) |
| `auto_mode` | `map["channel/action"]bool` | all `false` (approval required) |
| `follow_up_not_now_days` | int | `60` |
| `owner_profile` | `OwnerProfile` | empty |
| `inbox_cursor_at` | time of the newest message the inbox has processed | unset |

## 8. Web

> **From R8 this section is history.** The `html/template` screens, htmx and `design/styles.css` were removed by CO-170. The screens are a React app over a JSON API, behind a sign-in. See [architecture-web.md](./architecture-web.md) §9 and §10. The origin rule below still holds; `auth.Gate` applies it.

The look is fixed by the approved design in [`design/`](../design/README.md): one HTML file per screen and the tokens in `design/styles.css`.

Server-rendered HTML from `html/template`, with [htmx](https://htmx.org) for partial updates, both embedded in the binary with `embed`. Charts are inline SVG rendered on the server. No JavaScript build step and no runtime besides the binary.

| Route | Screen | Release |
|---|---|---|
| `GET /` | Overview | R1 |
| `GET /approvals`, `POST /approvals/{id}/{approve,reject,snooze}`, `POST /messages/{id}/edit` | Approvals | R1 |
| `GET /inbox` | Inbox | R1 |
| `GET /leads`, `GET /leads/{id}`, `POST /leads`, `POST /leads/import`, `POST /leads/{id}/stage` | Leads | R1 |
| `GET /campaigns`, `POST /campaigns`, `GET /campaigns/{id}`, `POST /campaigns/{id}` | Campaign setup | R1 |
| `GET /channels`, `POST /channels/email/test`, `POST /channels/{name}/resume`, `POST /channels/unresolved/{id}/sent`, `POST /channels/unresolved/{id}/not-sent` | Channels | R1 |
| `GET /settings`, `POST /settings`, `GET /settings/profile`, `POST /settings/profile`, `GET /settings/countries`, `POST /settings/countries/{code}` | Settings | R0–R1 |
| `GET /costs` | Costs | R0 |
| `GET /system` | System | R0 |
| `POST /pause`, `POST /resume` | Global pause | R0 |

Every `POST` requires the `Origin` or `Referer` header to match the listen address, so another site open in the browser cannot trigger actions. Every request also requires a loopback `Host` (`127.0.0.1`, `localhost` or `[::1]`), so a DNS-rebinding page cannot read the dashboard (CO-008).

## 9. Invariants

These hold in every release. A change that breaks one is a blocker.

1. **One path to the outside.** Every outbound message goes `safety.Guard.Authorize` → `Guard.Begin` → `channel.Sender.Send` → `Guard.Confirm` or `Guard.Fail`. No package calls a `Sender` any other way.
2. **Never twice.** `send_ledger.message_id` is unique. An intent row with neither `confirmed_at` nor `failed_at` is never retried automatically; it is shown to the owner.
3. **Do-not-contact is permanent** and checked on every send. A `possible` match blocks the send and raises a `needs_review` alert.
4. **The action log is complete.** Every state change the bot makes writes an `actions` row in the same transaction where there is one.
5. **Only stated facts.** Drafts may state facts only from the owner profile and from stored observations about the lead. Opt-out line, name and business address are appended by code, not written by the model.
6. **No live sends during the build.** Tests use in-process fake SMTP, IMAP and OpenRouter servers. Only the owner performs the first live send, following the go-live runbook.
7. **Local only.** The server binds to loopback. Secrets stay in `secrets.env`.
8. **The bot reads only its own mail.** The email channel fetches, for each mailbox in the pool, only messages addressed to that mailbox, plus the owner's sent replies in threads the bot started (architecture-fleet §13; version 1's `EMAIL_ADDRESS` becomes mailbox 1).
