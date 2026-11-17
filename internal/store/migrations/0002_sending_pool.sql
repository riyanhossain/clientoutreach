-- R3's sending pool, architecture-fleet §13.1: the only R3 instance
-- migration. Never edit this file once merged; a schema change is a new
-- migration.
--
-- Version 1's mailbox becomes mailbox 1 through pool.Adopt, which also fills
-- mailbox_id on the messages and send_ledger rows already here, so those
-- columns are NULL until then. A mailbox is never deleted (status 'removed'),
-- so the rows that reference it always resolve.

CREATE TABLE mailboxes (
    id              INTEGER PRIMARY KEY,
    way             TEXT    NOT NULL CHECK (way IN ('gmail', 'other', 'own_server')),
    address         TEXT    NOT NULL UNIQUE,
    login           TEXT    NOT NULL,
    imap_addr       TEXT    NOT NULL,
    smtp_addr       TEXT    NOT NULL,
    domain          TEXT    NOT NULL,
    cap_per_day     INTEGER NOT NULL CHECK (cap_per_day BETWEEN 1 AND 50),
    status          TEXT    NOT NULL CHECK (status IN ('ok', 'paused', 'removed')),
    pause_reason    TEXT    NOT NULL,
    paused_at       INTEGER,
    resumed_at      INTEGER,
    ramp_started_at INTEGER,
    inbox_cursor_at INTEGER,
    created_at      INTEGER NOT NULL
) STRICT;

CREATE TABLE mailbox_events (
    id           INTEGER PRIMARY KEY,
    mailbox_id   INTEGER NOT NULL REFERENCES mailboxes (id),
    kind         TEXT    NOT NULL CHECK (kind IN ('bounce', 'stop', 'refusal')),
    message_id   INTEGER NOT NULL REFERENCES messages (id),
    names_server INTEGER NOT NULL,
    at           INTEGER NOT NULL,
    UNIQUE (kind, message_id)
) STRICT;

CREATE TRIGGER mailbox_events_no_update BEFORE UPDATE ON mailbox_events
BEGIN
    SELECT RAISE(ABORT, 'mailbox_events is append-only');
END;

CREATE TRIGGER mailbox_events_no_delete BEFORE DELETE ON mailbox_events
BEGIN
    SELECT RAISE(ABORT, 'mailbox_events is append-only');
END;

CREATE TABLE mail_domains (
    domain         TEXT    NOT NULL PRIMARY KEY,
    dkim_selector  TEXT    NOT NULL,
    checked_at     INTEGER,
    dns_ok         INTEGER NOT NULL,
    result_json    TEXT    NOT NULL,
    test_sent_at   INTEGER,
    test_passed_at INTEGER
) STRICT;

ALTER TABLE messages ADD COLUMN mailbox_id INTEGER REFERENCES mailboxes (id);
ALTER TABLE send_ledger ADD COLUMN mailbox_id INTEGER REFERENCES mailboxes (id);
CREATE INDEX send_ledger_mailbox_id_intent_at ON send_ledger (mailbox_id, intent_at);

ALTER TABLE campaigns ADD COLUMN trust TEXT NOT NULL DEFAULT 'review_all' CHECK (trust IN ('review_all', 'trusted'));
ALTER TABLE campaigns ADD COLUMN trust_since_at INTEGER;
