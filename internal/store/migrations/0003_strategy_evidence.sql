-- R4's strategy and evidence, architecture-fleet §14.1: the only R4 instance
-- migration. Never edit this file once merged; a schema change is a new
-- migration.
--
-- At most one strategy version is approved at a time; approving another
-- supersedes it in the same transaction. Evidence is quoted word for word from
-- a lead's own site, so a stored quote is never changed or removed.

CREATE TABLE strategies (
    id            INTEGER PRIMARY KEY,
    version       INTEGER NOT NULL UNIQUE,
    status        TEXT    NOT NULL CHECK (status IN ('writing', 'proposed', 'approved', 'superseded',
                      'discarded', 'failed')),
    origin        TEXT    NOT NULL CHECK (origin IN ('bot', 'owner', 'dictated')),
    based_on      INTEGER REFERENCES strategies (id),
    dictated_text TEXT    NOT NULL,
    sections_json TEXT    NOT NULL,
    missing_json  TEXT    NOT NULL,
    fail_reason   TEXT    NOT NULL,
    created_at    INTEGER NOT NULL,
    decided_at    INTEGER
) STRICT;

CREATE UNIQUE INDEX strategies_one_approved ON strategies (status) WHERE status = 'approved';

CREATE TABLE evidence (
    id       INTEGER PRIMARY KEY,
    lead_id  INTEGER NOT NULL REFERENCES leads (id),
    quote    TEXT    NOT NULL,
    page_url TEXT    NOT NULL,
    bears_on TEXT    NOT NULL CHECK (bears_on IN ('what', 'who', 'need')),
    found_at INTEGER NOT NULL,
    UNIQUE (lead_id, page_url, quote)
) STRICT;

CREATE TRIGGER evidence_no_update BEFORE UPDATE ON evidence
BEGIN
    SELECT RAISE(ABORT, 'evidence is append-only');
END;

CREATE TRIGGER evidence_no_delete BEFORE DELETE ON evidence
BEGIN
    SELECT RAISE(ABORT, 'evidence is append-only');
END;

ALTER TABLE campaigns ADD COLUMN strategy_id INTEGER REFERENCES strategies (id);
