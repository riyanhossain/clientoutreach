-- One mail server across the fleet, architecture-fleet §13.4 (CO-063). Never
-- edit this file once merged; a schema change is a new migration.

-- Confirmed own_server first contacts per server and per the sending bot's
-- local day (YYYY-MM-DD), for the server-wide ramp.
CREATE TABLE server_sends (
    server_ipv4 TEXT    NOT NULL,
    day         TEXT    NOT NULL,
    count       INTEGER NOT NULL,
    PRIMARY KEY (server_ipv4, day)
) STRICT;

-- The sends server_sends has counted, so a repeated claim counts once. A
-- message id is its bot's own, so the slot is part of the key.
CREATE TABLE server_claims (
    slot       INTEGER NOT NULL,
    message_id INTEGER NOT NULL,
    PRIMARY KEY (slot, message_id)
) STRICT;

-- A refusal or blocklisting that names the server holds every bot until the
-- owner resumes it on any bot; resumed_at is NULL while it holds.
CREATE TABLE server_pauses (
    id          INTEGER PRIMARY KEY,
    server_ipv4 TEXT    NOT NULL,
    reason      TEXT    NOT NULL,
    paused_at   INTEGER NOT NULL,
    resumed_at  INTEGER
) STRICT;
