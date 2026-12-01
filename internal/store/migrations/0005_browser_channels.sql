-- R6's browser channels, architecture-fleet §16.8: the only R6 instance
-- migration. Never edit this file once merged; a schema change is a new
-- migration.
--
-- A signal is why the bot may contact a person on a browser network (R6-6).
-- external_id is the network's own id for the post, reply, acceptance or
-- message, so a signal read twice is kept once.

CREATE TABLE signals (
    id          INTEGER PRIMARY KEY,
    lead_id     INTEGER NOT NULL REFERENCES leads (id),
    campaign_id INTEGER,
    channel     TEXT    NOT NULL,
    kind        TEXT    NOT NULL CHECK (kind IN ('intent_post', 'comment_reply', 'connection_accepted', 'message')),
    url         TEXT    NOT NULL,
    text        TEXT    NOT NULL,
    external_id TEXT    NOT NULL,
    at          INTEGER NOT NULL,
    drafted_at  INTEGER,
    created_at  INTEGER NOT NULL,
    UNIQUE (channel, kind, external_id)
) STRICT;

CREATE INDEX signals_lead_id_channel ON signals (lead_id, channel);
CREATE INDEX signals_drafted_at ON signals (drafted_at);

-- A browser message's action ("comment", "connect" or "message"). Empty, for
-- every email, means the action is derived from the message as before.
ALTER TABLE messages ADD COLUMN action TEXT NOT NULL DEFAULT '';
