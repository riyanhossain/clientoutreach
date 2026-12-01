-- R7's improvement tools, architecture-fleet §17.3: the only R7 instance
-- migration. Never edit this file once merged; a schema change is a new
-- migration.
--
-- An experiment, a review and a suggestion are the record of what the bot
-- compared and suggested, so none is ever deleted. An ended experiment and a
-- decided suggestion never change, so nothing is applied twice (R7-6).

CREATE TABLE experiments (
    id               INTEGER PRIMARY KEY,
    campaign_id      INTEGER NOT NULL REFERENCES campaigns (id),
    variant_ids_json TEXT    NOT NULL,
    started_at       INTEGER NOT NULL,
    ended_at         INTEGER,
    end_reason       TEXT    NOT NULL CHECK (end_reason IN ('', 'angles_changed')),
    CHECK ((ended_at IS NULL) = (end_reason = ''))
) STRICT;

CREATE UNIQUE INDEX experiments_one_running ON experiments (campaign_id) WHERE ended_at IS NULL;

CREATE TRIGGER experiments_ended_no_update BEFORE UPDATE ON experiments
WHEN OLD.ended_at IS NOT NULL
BEGIN
    SELECT RAISE(ABORT, 'an ended experiment never changes');
END;

CREATE TRIGGER experiments_no_delete BEFORE DELETE ON experiments
BEGIN
    SELECT RAISE(ABORT, 'experiments are never deleted');
END;

CREATE TABLE reviews (
    id         INTEGER PRIMARY KEY,
    week_at    INTEGER NOT NULL UNIQUE,
    body_json  TEXT    NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TRIGGER reviews_no_update BEFORE UPDATE ON reviews
BEGIN
    SELECT RAISE(ABORT, 'reviews is append-only');
END;

CREATE TRIGGER reviews_no_delete BEFORE DELETE ON reviews
BEGIN
    SELECT RAISE(ABORT, 'reviews is append-only');
END;

CREATE TABLE suggestions (
    id            INTEGER PRIMARY KEY,
    review_id     INTEGER REFERENCES reviews (id),
    kind          TEXT    NOT NULL CHECK (kind IN ('retire_variant', 'try_variant', 'rewrite_step')),
    campaign_id   INTEGER NOT NULL REFERENCES campaigns (id),
    variant_id    INTEGER REFERENCES variants (id),
    step_no       INTEGER,
    new_name      TEXT    NOT NULL,
    new_brief     TEXT    NOT NULL,
    before_json   TEXT    NOT NULL,
    evidence_json TEXT    NOT NULL,
    status        TEXT    NOT NULL CHECK (status IN ('open', 'applied', 'dismissed', 'stale')),
    created_at    INTEGER NOT NULL,
    decided_at    INTEGER,
    CHECK ((status = 'open') = (decided_at IS NULL))
) STRICT;

-- COALESCE because a UNIQUE index treats every NULL as distinct: without it,
-- suggestions with no variant or no step would never collide.
CREATE UNIQUE INDEX suggestions_one_open ON suggestions
    (kind, campaign_id, COALESCE(variant_id, 0), COALESCE(step_no, 0)) WHERE status = 'open';

CREATE TRIGGER suggestions_decided_no_update BEFORE UPDATE ON suggestions
WHEN OLD.status != 'open'
BEGIN
    SELECT RAISE(ABORT, 'a decided suggestion never changes');
END;

CREATE TRIGGER suggestions_no_delete BEFORE DELETE ON suggestions
BEGIN
    SELECT RAISE(ABORT, 'suggestions are never deleted');
END;
