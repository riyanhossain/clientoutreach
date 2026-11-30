-- R5's social publishing, architecture-fleet §15.2: the only R5 instance
-- migration. Never edit this file once merged; a schema change is a new
-- migration.
--
-- A post is a broadcast with no lead, so it cannot be a message. It gets its
-- own tables, and send_ledger, on which "never twice" rests (invariant 2),
-- holds one row per post target beside one per message.

CREATE TABLE posts (
    id             INTEGER PRIMARY KEY,
    week_of        TEXT    NOT NULL,
    body           TEXT    NOT NULL,
    original_body  TEXT,
    status         TEXT    NOT NULL CHECK (status IN ('draft', 'approved', 'rejected', 'cancelled')),
    scheduled_at   INTEGER NOT NULL,
    missing_json   TEXT    NOT NULL,
    prompt_id      TEXT    NOT NULL,
    prompt_version INTEGER NOT NULL,
    model          TEXT    NOT NULL,
    created_at     INTEGER NOT NULL,
    decided_at     INTEGER
) STRICT;

CREATE INDEX posts_week_of ON posts (week_of);
CREATE INDEX posts_status_scheduled_at ON posts (status, scheduled_at);

CREATE TABLE post_targets (
    id           INTEGER PRIMARY KEY,
    post_id      INTEGER NOT NULL REFERENCES posts (id),
    network      TEXT    NOT NULL,
    status       TEXT    NOT NULL CHECK (status IN ('waiting', 'handed_over', 'published', 'failed', 'cancelled')),
    external_id  TEXT    NOT NULL,
    url          TEXT    NOT NULL,
    error        TEXT    NOT NULL,
    published_at INTEGER,
    updated_at   INTEGER NOT NULL,
    UNIQUE (post_id, network)
) STRICT;

-- SQLite cannot relax NOT NULL or add a CHECK in place, so send_ledger is
-- rebuilt by its documented procedure (lang_altertable.html, "Making Other
-- Kinds Of Table Schema Changes"): create, copy, drop, rename, re-index.
-- Foreign keys stay on, since the migration runs inside a transaction where
-- PRAGMA foreign_keys does nothing; that is safe because no trigger, view or
-- foreign key refers to send_ledger, so dropping it touches no other table.
CREATE TABLE new_send_ledger (
    id             INTEGER PRIMARY KEY,
    message_id     INTEGER UNIQUE REFERENCES messages (id),
    channel        TEXT    NOT NULL,
    action         TEXT    NOT NULL,
    to_addr        TEXT    NOT NULL,
    intent_at      INTEGER NOT NULL,
    confirmed_at   INTEGER,
    failed_at      INTEGER,
    external_id    TEXT    NOT NULL,
    fail_reason    TEXT    NOT NULL,
    mailbox_id     INTEGER REFERENCES mailboxes (id),
    post_target_id INTEGER UNIQUE REFERENCES post_targets (id),
    CHECK ((message_id IS NULL) <> (post_target_id IS NULL))
) STRICT;

INSERT INTO new_send_ledger (id, message_id, channel, action, to_addr, intent_at, confirmed_at, failed_at,
        external_id, fail_reason, mailbox_id)
    SELECT id, message_id, channel, action, to_addr, intent_at, confirmed_at, failed_at,
        external_id, fail_reason, mailbox_id
    FROM send_ledger;

DROP TABLE send_ledger;
ALTER TABLE new_send_ledger RENAME TO send_ledger;
CREATE INDEX send_ledger_mailbox_id_intent_at ON send_ledger (mailbox_id, intent_at);
