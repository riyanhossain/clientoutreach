-- CO-197, architecture-r9 §6.4 and §6.5: every lead's verdict before it is
-- drafted, and the cache of web search results. Never edit this file once
-- merged; a schema change is a new migration.
--
-- A lead's newest verifications row is its verdict. Rows are never changed:
-- the owner's own decision is a row of its own.

CREATE TABLE verifications (
    id           INTEGER PRIMARY KEY,
    lead_id      INTEGER NOT NULL REFERENCES leads (id),
    verdict      TEXT    NOT NULL CHECK (verdict IN ('verified', 'unsure', 'reject')),
    decided_by   TEXT    NOT NULL CHECK (decided_by IN ('agent', 'owner')),
    reason       TEXT    NOT NULL,
    signals_json TEXT    NOT NULL,
    sources_json TEXT    NOT NULL,
    model        TEXT    NOT NULL,
    checked_at   INTEGER NOT NULL
) STRICT;

CREATE INDEX verifications_lead_checked ON verifications (lead_id, checked_at);

CREATE TRIGGER verifications_no_update BEFORE UPDATE ON verifications
BEGIN
    SELECT RAISE(ABORT, 'verifications is append-only');
END;

CREATE TRIGGER verifications_no_delete BEFORE DELETE ON verifications
BEGIN
    SELECT RAISE(ABORT, 'verifications is append-only');
END;

-- One row per query; code treats a row as fresh for 30 days.
CREATE TABLE web_searches (
    query        TEXT    NOT NULL PRIMARY KEY,
    results_json TEXT    NOT NULL,
    searched_at  INTEGER NOT NULL
) STRICT;
