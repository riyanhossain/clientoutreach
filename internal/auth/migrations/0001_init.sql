-- auth.db's schema, architecture-web §7. Never edit this file once merged; a
-- schema change is a new migration. Times are INTEGER UTC unix milliseconds.

-- The one owner account.
CREATE TABLE owner (
    email               TEXT    NOT NULL,
    password_hash       BLOB    NOT NULL, -- PBKDF2-HMAC-SHA256
    salt                BLOB    NOT NULL,
    iterations          INTEGER NOT NULL,
    created_at          INTEGER NOT NULL,
    password_changed_at INTEGER NOT NULL
) STRICT;

-- The SHA-256 of the one setup code, while no owner exists.
CREATE TABLE setup (
    code_hash  BLOB    NOT NULL,
    created_at INTEGER NOT NULL
) STRICT;

CREATE TABLE sessions (
    token_hash   BLOB    NOT NULL PRIMARY KEY, -- SHA-256 of the cookie's token
    host         TEXT    NOT NULL,
    created_at   INTEGER NOT NULL,
    last_seen_at INTEGER NOT NULL,
    expires_at   INTEGER NOT NULL
) STRICT;

CREATE TABLE sign_in_failures (
    addr TEXT    NOT NULL,
    at   INTEGER NOT NULL
) STRICT;

CREATE INDEX sign_in_failures_addr_at ON sign_in_failures (addr, at);
