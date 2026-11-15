-- The whole R0–R1 schema, architecture §4. Never edit this file once merged;
-- a schema change is a new migration.
--
-- Columns are NOT NULL unless §4 marks them NULL. Tables are STRICT so the
-- §4 conventions are enforced rather than advisory: times and money are
-- INTEGER (unix milliseconds, millionths of a dollar), JSON is TEXT, and
-- booleans are INTEGER 0 or 1. Bind JSON as a Go string, not []byte, which
-- SQLite stores as a BLOB.

CREATE TABLE settings (
    key        TEXT    NOT NULL PRIMARY KEY,
    value_json TEXT    NOT NULL,
    updated_at INTEGER NOT NULL
) STRICT;

CREATE TABLE countries (
    code        TEXT    NOT NULL PRIMARY KEY, -- ISO 3166-1 alpha-2
    name        TEXT    NOT NULL,
    tier        INTEGER NOT NULL,
    email_mode  TEXT    NOT NULL CHECK (email_mode IN ('on', 'published_only', 'companies_only', 'off')),
    verified_at INTEGER,
    note        TEXT    NOT NULL
) STRICT;

CREATE TABLE uptime_spans (
    id           INTEGER PRIMARY KEY,
    started_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL
) STRICT;

CREATE TABLE actions (
    id             INTEGER PRIMARY KEY,
    at             INTEGER NOT NULL,
    type           TEXT    NOT NULL,
    channel        TEXT    NOT NULL,
    campaign_id    INTEGER,
    lead_id        INTEGER,
    variant_id     INTEGER,
    prompt_id      TEXT    NOT NULL,
    prompt_version INTEGER NOT NULL,
    model          TEXT    NOT NULL,
    result         TEXT    NOT NULL CHECK (result IN ('success', 'failed', 'skipped')),
    reason         TEXT    NOT NULL,
    duration_ms    INTEGER NOT NULL,
    cost_micros    INTEGER NOT NULL,
    detail_json    TEXT    NOT NULL
) STRICT;
CREATE INDEX actions_at ON actions (at);
CREATE INDEX actions_type_at ON actions (type, at);
CREATE INDEX actions_lead_id_at ON actions (lead_id, at);

CREATE TRIGGER actions_no_update BEFORE UPDATE ON actions
BEGIN
    SELECT RAISE(ABORT, 'actions is append-only');
END;

CREATE TRIGGER actions_no_delete BEFORE DELETE ON actions
BEGIN
    SELECT RAISE(ABORT, 'actions is append-only');
END;

CREATE TABLE jobs (
    id           INTEGER PRIMARY KEY,
    kind         TEXT    NOT NULL,
    payload_json TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('queued', 'running', 'done', 'failed', 'dead')),
    run_at       INTEGER NOT NULL,
    attempts     INTEGER NOT NULL,
    max_attempts INTEGER NOT NULL,
    last_error   TEXT    NOT NULL,
    locked_at    INTEGER,
    dedupe_key   TEXT    UNIQUE, -- NULL when a job needs no de-duplication; NULLs never conflict
    created_at   INTEGER NOT NULL,
    finished_at  INTEGER
) STRICT;
CREATE INDEX jobs_status_run_at ON jobs (status, run_at);

CREATE TABLE schedules (
    name        TEXT    NOT NULL PRIMARY KEY,
    kind        TEXT    NOT NULL,
    every_ms    INTEGER NOT NULL,
    next_run_at INTEGER NOT NULL,
    last_run_at INTEGER
) STRICT;

CREATE TABLE llm_calls (
    id             INTEGER PRIMARY KEY,
    at             INTEGER NOT NULL,
    task           TEXT    NOT NULL,
    model          TEXT    NOT NULL,
    prompt_id      TEXT    NOT NULL,
    prompt_version INTEGER NOT NULL,
    input_tokens   INTEGER NOT NULL,
    output_tokens  INTEGER NOT NULL,
    cost_micros    INTEGER NOT NULL,
    duration_ms    INTEGER NOT NULL,
    lead_id        INTEGER,
    status         TEXT    NOT NULL CHECK (status IN ('ok', 'error', 'budget')),
    error          TEXT    NOT NULL
) STRICT;

CREATE TABLE alerts (
    id      INTEGER PRIMARY KEY,
    at      INTEGER NOT NULL,
    kind    TEXT    NOT NULL,
    title   TEXT    NOT NULL,
    body    TEXT    NOT NULL,
    lead_id INTEGER,
    read_at INTEGER
) STRICT;

CREATE TABLE leads (
    id           INTEGER PRIMARY KEY,
    kind         TEXT    NOT NULL,
    name         TEXT    NOT NULL,
    website      TEXT    NOT NULL,
    domain       TEXT    NOT NULL,
    country      TEXT    NOT NULL,
    city         TEXT    NOT NULL,
    segment      TEXT    NOT NULL,
    stage        TEXT    NOT NULL CHECK (stage IN ('found', 'qualified', 'contacted', 'replied', 'positive',
                     'call_booked', 'won', 'lost', 'disqualified', 'do_not_contact')),
    score        INTEGER,
    score_reason TEXT    NOT NULL,
    source       TEXT    NOT NULL,
    source_ref   TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    updated_at   INTEGER NOT NULL,
    UNIQUE (source, source_ref)
) STRICT;
CREATE INDEX leads_domain ON leads (domain);
CREATE INDEX leads_stage ON leads (stage);

CREATE TABLE lead_identities (
    id         INTEGER PRIMARY KEY,
    lead_id    INTEGER NOT NULL REFERENCES leads (id),
    channel    TEXT    NOT NULL,
    kind       TEXT    NOT NULL,
    value      TEXT    NOT NULL,
    normalized TEXT    NOT NULL,
    published  INTEGER NOT NULL,
    UNIQUE (channel, normalized)
) STRICT;

CREATE TABLE site_checks (
    id            INTEGER PRIMARY KEY,
    lead_id       INTEGER NOT NULL REFERENCES leads (id),
    checked_at    INTEGER NOT NULL,
    final_url     TEXT    NOT NULL,
    status        INTEGER NOT NULL, -- HTTP status code
    load_ms       INTEGER NOT NULL,
    findings_json TEXT    NOT NULL,
    emails_json   TEXT    NOT NULL
) STRICT;

CREATE TABLE campaigns (
    id                 INTEGER PRIMARY KEY,
    name               TEXT    NOT NULL UNIQUE,
    segment            TEXT    NOT NULL,
    source             TEXT    NOT NULL,
    source_config_json TEXT    NOT NULL,
    channel            TEXT    NOT NULL,
    countries_json     TEXT    NOT NULL,
    daily_cap          INTEGER NOT NULL,
    min_score          INTEGER NOT NULL,
    status             TEXT    NOT NULL,
    created_at         INTEGER NOT NULL
) STRICT;

CREATE TABLE campaign_steps (
    id          INTEGER PRIMARY KEY,
    campaign_id INTEGER NOT NULL REFERENCES campaigns (id),
    step_no     INTEGER NOT NULL,
    offset_days INTEGER NOT NULL,
    brief       TEXT    NOT NULL,
    UNIQUE (campaign_id, step_no)
) STRICT;

CREATE TABLE variants (
    id          INTEGER PRIMARY KEY,
    campaign_id INTEGER NOT NULL REFERENCES campaigns (id),
    name        TEXT    NOT NULL,
    brief       TEXT    NOT NULL,
    active      INTEGER NOT NULL,
    UNIQUE (campaign_id, name)
) STRICT;

CREATE TABLE enrollments (
    id          INTEGER PRIMARY KEY,
    lead_id     INTEGER NOT NULL REFERENCES leads (id),
    campaign_id INTEGER NOT NULL REFERENCES campaigns (id),
    variant_id  INTEGER NOT NULL REFERENCES variants (id),
    status      TEXT    NOT NULL CHECK (status IN ('drafting', 'pending_approval', 'active', 'stopped', 'completed')),
    stop_reason TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    updated_at  INTEGER NOT NULL,
    UNIQUE (lead_id, campaign_id)
) STRICT;

CREATE TABLE messages (
    id             INTEGER PRIMARY KEY,
    lead_id        INTEGER NOT NULL REFERENCES leads (id),
    enrollment_id  INTEGER,
    channel        TEXT    NOT NULL,
    direction      TEXT    NOT NULL CHECK (direction IN ('out', 'in')),
    step_no        INTEGER,
    to_addr        TEXT    NOT NULL,
    from_addr      TEXT    NOT NULL,
    subject        TEXT    NOT NULL,
    body           TEXT    NOT NULL,
    original_body  TEXT,
    status         TEXT    NOT NULL CHECK (status IN ('draft', 'approved', 'rejected', 'scheduled', 'sending',
                       'sent', 'failed', 'cancelled', 'received')),
    scheduled_at   INTEGER,
    sent_at        INTEGER,
    external_id    TEXT    NOT NULL,
    in_reply_to    TEXT    NOT NULL,
    prompt_id      TEXT    NOT NULL,
    prompt_version INTEGER NOT NULL,
    model          TEXT    NOT NULL,
    classification TEXT    NOT NULL,
    created_at     INTEGER NOT NULL
) STRICT;
CREATE INDEX messages_external_id ON messages (external_id);
CREATE INDEX messages_status_scheduled_at ON messages (status, scheduled_at);

CREATE TABLE approval_items (
    id            INTEGER PRIMARY KEY,
    kind          TEXT    NOT NULL,
    enrollment_id INTEGER,
    lead_id       INTEGER NOT NULL REFERENCES leads (id),
    urgent        INTEGER NOT NULL,
    status        TEXT    NOT NULL CHECK (status IN ('pending', 'approved', 'rejected', 'snoozed')),
    reject_reason TEXT    NOT NULL,
    snoozed_until INTEGER, -- unix milliseconds, like the *_at columns
    created_at    INTEGER NOT NULL,
    decided_at    INTEGER
) STRICT;

CREATE TABLE approval_messages (
    item_id    INTEGER NOT NULL REFERENCES approval_items (id),
    message_id INTEGER NOT NULL REFERENCES messages (id),
    PRIMARY KEY (item_id, message_id)
) STRICT;

CREATE TABLE suppressions (
    id                INTEGER PRIMARY KEY,
    kind              TEXT    NOT NULL,
    value             TEXT    NOT NULL, -- normalised
    reason            TEXT    NOT NULL,
    lead_id           INTEGER,
    source_message_id INTEGER,
    created_at        INTEGER NOT NULL,
    UNIQUE (kind, value)
) STRICT;

CREATE TRIGGER suppressions_no_delete BEFORE DELETE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'suppressions are permanent');
END;

CREATE TABLE send_ledger (
    id           INTEGER PRIMARY KEY,
    message_id   INTEGER NOT NULL UNIQUE REFERENCES messages (id),
    channel      TEXT    NOT NULL,
    action       TEXT    NOT NULL,
    to_addr      TEXT    NOT NULL,
    intent_at    INTEGER NOT NULL,
    confirmed_at INTEGER,
    failed_at    INTEGER,
    external_id  TEXT    NOT NULL,
    fail_reason  TEXT    NOT NULL
) STRICT;

CREATE TABLE channel_state (
    channel         TEXT    NOT NULL PRIMARY KEY,
    status          TEXT    NOT NULL,
    reason          TEXT    NOT NULL,
    last_success_at INTEGER,
    last_error      TEXT    NOT NULL,
    updated_at      INTEGER NOT NULL
) STRICT;
