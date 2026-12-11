-- CO-183, architecture-r9 §6.2: whether a recipient's domain receives mail,
-- as DNS last answered it. Never edit this file once merged; a schema change
-- is a new migration.
--
-- Only definite answers are kept: a lookup that failed stores nothing.
-- Code treats a yes as fresh for 30 days and a no for 7, then asks again.

CREATE TABLE recipient_domains (
    domain        TEXT    NOT NULL PRIMARY KEY,
    receives_mail INTEGER NOT NULL,
    checked_at    INTEGER NOT NULL
) STRICT;
