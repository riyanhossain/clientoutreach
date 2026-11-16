-- The fleet's schema, architecture-fleet §5. Never edit this file once merged;
-- a schema change is a new migration.
--
-- The instance database's conventions apply: columns are NOT NULL unless §5
-- marks them NULL; tables are STRICT; times are INTEGER UTC unix milliseconds,
-- money INTEGER millionths of a dollar, JSON TEXT, booleans INTEGER 0 or 1.

CREATE TABLE bots (
    slot          INTEGER NOT NULL PRIMARY KEY CHECK (slot BETWEEN 1 AND 5),
    slug          TEXT    NOT NULL,
    name          TEXT    NOT NULL,
    goal          TEXT    NOT NULL,
    brief         TEXT    NOT NULL,
    container     TEXT    NOT NULL,
    port          INTEGER NOT NULL,
    budget_micros INTEGER NOT NULL,
    created_at    INTEGER NOT NULL,
    archived_at   INTEGER
) STRICT;

-- Unique among active bots only, so an archived bot's name can be used again.
CREATE UNIQUE INDEX bots_active_slug ON bots (slug) WHERE archived_at IS NULL;

CREATE TABLE suppressions (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'domain')),
    value      TEXT    NOT NULL, -- normalised
    reason     TEXT    NOT NULL,
    slot       INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    UNIQUE (kind, value)
) STRICT;

CREATE TRIGGER suppressions_no_update BEFORE UPDATE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'suppressions are permanent');
END;

CREATE TRIGGER suppressions_no_delete BEFORE DELETE ON suppressions
BEGIN
    SELECT RAISE(ABORT, 'suppressions are permanent');
END;

CREATE TABLE contacts (
    id          INTEGER PRIMARY KEY,
    kind        TEXT    NOT NULL CHECK (kind IN ('email', 'domain')),
    value       TEXT    NOT NULL, -- normalised
    holder_slot INTEGER NOT NULL,
    first_at    INTEGER NOT NULL,
    last_at     INTEGER NOT NULL,
    replied     INTEGER NOT NULL CHECK (replied IN (0, 1)),
    UNIQUE (kind, value)
) STRICT;

CREATE TABLE samples (
    at        INTEGER NOT NULL,
    container TEXT    NOT NULL,
    cpu_milli INTEGER NOT NULL, -- tenths of a percent
    mem_bytes INTEGER NOT NULL,
    rx_bytes  INTEGER NOT NULL,
    tx_bytes  INTEGER NOT NULL
) STRICT;
CREATE INDEX samples_container_at ON samples (container, at);

CREATE TABLE events (
    id          INTEGER PRIMARY KEY,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL,
    slot        INTEGER,
    detail_json TEXT    NOT NULL
) STRICT;
