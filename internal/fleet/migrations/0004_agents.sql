-- Agents by ID, architecture-web §6.2 (CO-154): the register of bots in slots
-- 1 to 5 becomes a register of agents, each with its own ID and no cap, and
-- every slot column becomes the agent's ID. No install has data that must be
-- carried over (decision 8), so each table that named a slot is rebuilt
-- empty. Never edit this file once merged; a schema change is a new
-- migration.

DROP TABLE bots;

CREATE TABLE agents (
    id         TEXT    NOT NULL PRIMARY KEY,
    name       TEXT    NOT NULL,
    goal       TEXT    NOT NULL,
    state      TEXT    NOT NULL CHECK (state IN ('running', 'paused')),
    env_slot   INTEGER CHECK (env_slot BETWEEN 1 AND 5), -- the environment it uses; NULL for none
    created_at INTEGER NOT NULL
) STRICT;

-- Dropping the table drops its triggers, which are recreated below: shared
-- lists only grow (invariant 10).
DROP TABLE suppressions;

CREATE TABLE suppressions (
    id         INTEGER PRIMARY KEY,
    kind       TEXT    NOT NULL CHECK (kind IN ('email', 'domain', 'handle')),
    value      TEXT    NOT NULL, -- normalised
    reason     TEXT    NOT NULL,
    agent_id   TEXT    NOT NULL,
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

-- agent_id is the holder: the last agent whose claim was allowed.
DROP TABLE contacts;

CREATE TABLE contacts (
    id       INTEGER PRIMARY KEY,
    kind     TEXT    NOT NULL CHECK (kind IN ('email', 'domain', 'handle')),
    value    TEXT    NOT NULL, -- normalised
    agent_id TEXT    NOT NULL,
    first_at INTEGER NOT NULL,
    last_at  INTEGER NOT NULL,
    replied  INTEGER NOT NULL CHECK (replied IN (0, 1)),
    UNIQUE (kind, value)
) STRICT;

-- agent_id is NULL for an event of the fleet itself.
DROP TABLE events;

CREATE TABLE events (
    id          INTEGER PRIMARY KEY,
    at          INTEGER NOT NULL,
    kind        TEXT    NOT NULL,
    agent_id    TEXT,
    detail_json TEXT    NOT NULL
) STRICT;

-- A message id is its agent's own, so the agent is part of the key.
DROP TABLE server_claims;

CREATE TABLE server_claims (
    agent_id   TEXT    NOT NULL,
    message_id INTEGER NOT NULL,
    PRIMARY KEY (agent_id, message_id)
) STRICT;

DROP TABLE browser_acts;

CREATE TABLE browser_acts (
    agent_id    TEXT    NOT NULL,
    message_id  INTEGER NOT NULL,
    env_slot    INTEGER NOT NULL,
    network     TEXT    NOT NULL,
    action      TEXT    NOT NULL,
    day         TEXT    NOT NULL,
    intent_at   INTEGER NOT NULL,
    done_at     INTEGER,
    failed_at   INTEGER,
    external_id TEXT    NOT NULL,
    PRIMARY KEY (agent_id, message_id)
) STRICT;
CREATE INDEX browser_acts_account_day ON browser_acts (env_slot, network, action, day);
