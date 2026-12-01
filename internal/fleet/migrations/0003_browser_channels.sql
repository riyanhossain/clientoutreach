-- Browser channels, architecture-fleet §16.8 (CO-111): environments, the
-- accounts signed in within them, and the counts that make an account's caps
-- shared. Never edit this file once merged; a schema change is a new migration.

-- One browser container, browser-N. Its name is unique among active ones only,
-- so an archived environment's name can be used again.
CREATE TABLE environments (
    slot        INTEGER NOT NULL PRIMARY KEY CHECK (slot BETWEEN 1 AND 5),
    name        TEXT    NOT NULL,
    container   TEXT    NOT NULL,
    created_at  INTEGER NOT NULL,
    archived_at INTEGER
) STRICT;
CREATE UNIQUE INDEX environments_active_name ON environments (name) WHERE archived_at IS NULL;

-- The environment a bot uses; NULL for none.
ALTER TABLE bots ADD COLUMN env_slot INTEGER CHECK (env_slot BETWEEN 1 AND 5);

-- One network signed in within one environment (§16.3).
CREATE TABLE accounts (
    env_slot          INTEGER NOT NULL CHECK (env_slot BETWEEN 1 AND 5),
    network           TEXT    NOT NULL,
    state             TEXT    NOT NULL CHECK (state IN ('signed_out', 'read_only', 'live', 'stopped')),
    stop_reason       TEXT    NOT NULL CHECK (stop_reason IN ('', 'login', 'verification', 'warning', 'page_changed')),
    terms_accepted_at INTEGER NOT NULL,
    signed_in_at      INTEGER,
    live_at           INTEGER,
    stopped_at        INTEGER,
    updated_at        INTEGER NOT NULL,
    PRIMARY KEY (env_slot, network)
) STRICT;

-- One row per bot and message, so a message is acted on once. day is the
-- fleet's local day (YYYY-MM-DD). No target and no text (§16.5).
CREATE TABLE browser_acts (
    slot        INTEGER NOT NULL,
    message_id  INTEGER NOT NULL,
    env_slot    INTEGER NOT NULL,
    network     TEXT    NOT NULL,
    action      TEXT    NOT NULL,
    day         TEXT    NOT NULL,
    intent_at   INTEGER NOT NULL,
    done_at     INTEGER,
    failed_at   INTEGER,
    external_id TEXT    NOT NULL,
    PRIMARY KEY (slot, message_id)
) STRICT;
CREATE INDEX browser_acts_account_day ON browser_acts (env_slot, network, action, day);

-- Reads per account, kind and the fleet's local day.
CREATE TABLE browser_reads (
    env_slot INTEGER NOT NULL,
    network  TEXT    NOT NULL,
    kind     TEXT    NOT NULL,
    day      TEXT    NOT NULL,
    count    INTEGER NOT NULL,
    PRIMARY KEY (env_slot, network, kind, day)
) STRICT;

-- The shared lists gain kind 'handle'. SQLite cannot change a CHECK in place,
-- so each table is rebuilt with every row and id copied, inside this
-- migration's one transaction. Shared lists only grow (invariant 10): the
-- triggers are dropped only to be recreated on the rebuilt table.
DROP TRIGGER suppressions_no_update;
DROP TRIGGER suppressions_no_delete;

CREATE TABLE suppressions_new (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'domain', 'handle')),
    value      TEXT    NOT NULL, -- normalised
    reason     TEXT    NOT NULL,
    slot       INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (kind, value)
) STRICT;
INSERT INTO suppressions_new (id, kind, value, reason, slot, created_at)
    SELECT id, kind, value, reason, slot, created_at FROM suppressions;
DROP TABLE suppressions;
ALTER TABLE suppressions_new RENAME TO suppressions;

CREATE TRIGGER suppressions_no_update BEFORE UPDATE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'suppressions are permanent');
END;

CREATE TRIGGER suppressions_no_delete BEFORE DELETE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'suppressions are permanent');
END;

CREATE TABLE contacts_new (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL CHECK (kind IN ('email', 'domain', 'handle')),
    value       TEXT    NOT NULL, -- normalised
    holder_slot INTEGER NOT NULL,
    first_at    INTEGER NOT NULL,
    last_at     INTEGER NOT NULL,
    replied     INTEGER NOT NULL CHECK (replied IN (0, 1)),
    UNIQUE (kind, value)
) STRICT;
INSERT INTO contacts_new (id, kind, value, holder_slot, first_at, last_at, replied)
    SELECT id, kind, value, holder_slot, first_at, last_at, replied FROM contacts;
DROP TABLE contacts;
ALTER TABLE contacts_new RENAME TO contacts;
