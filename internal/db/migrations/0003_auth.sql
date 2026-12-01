-- Authentication: account state, server-side sessions and age ratings that can be filtered on.

ALTER TABLE users ADD COLUMN disabled INTEGER NOT NULL DEFAULT 0;
-- With max_age_rating set, content without an age rating is hidden unless this is 1.
ALTER TABLE users ADD COLUMN allow_unrated INTEGER NOT NULL DEFAULT 0;
ALTER TABLE users ADD COLUMN password_changed_at TEXT;
ALTER TABLE users ADD COLUMN last_login_at TEXT;

-- The sessions table from 0001 was never used; it gets an id (so a user can list and revoke
-- sessions without seeing token hashes), sliding and absolute expiry, and device details.
DROP TABLE sessions;
CREATE TABLE sessions (
    id            INTEGER PRIMARY KEY,
    -- SHA-256 of the cookie token; the token itself is never stored.
    token_hash    BLOB NOT NULL UNIQUE,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    last_seen_at  TEXT NOT NULL DEFAULT (datetime('now')),
    -- Sliding expiry, moved forward while the session is used ...
    expires_at    TEXT NOT NULL,
    -- ... but never past this point.
    absolute_expires_at TEXT NOT NULL,
    persistent    INTEGER NOT NULL DEFAULT 1,
    user_agent    TEXT,
    ip            TEXT
);
CREATE INDEX idx_sessions_user ON sessions(user_id);
CREATE INDEX idx_sessions_expires ON sessions(expires_at);

-- age_rating is free text from ComicInfo.xml, OPF or series.nfo ("Teen", "MA15+", "FSK 16",
-- "Adults Only 18+", ...). age_min is the minimum age it stands for, or NULL if unknown.
-- Leading letters are stripped so that "MA15+", "PEGI 12" and "Mature 17+" yield their number.
ALTER TABLE books ADD COLUMN age_min INTEGER GENERATED ALWAYS AS (
    CASE
        WHEN age_rating IS NULL THEN NULL
        WHEN ltrim(lower(trim(age_rating)), 'abcdefghijklmnopqrstuvwxyz -:') GLOB '[0-9]*'
            THEN CAST(ltrim(lower(trim(age_rating)), 'abcdefghijklmnopqrstuvwxyz -:') AS INTEGER)
        WHEN lower(trim(age_rating)) IN ('everyone', 'e', 'g', 'all ages', 'early childhood', 'kids to adults') THEN 0
        WHEN lower(trim(age_rating)) IN ('pg') THEN 8
        WHEN lower(trim(age_rating)) IN ('teen', 't') THEN 13
        WHEN lower(trim(age_rating)) IN ('m', 'mature') THEN 17
        WHEN lower(trim(age_rating)) IN ('adult', 'adults only', 'r', 'x', 'explicit') THEN 18
        ELSE NULL
    END
) VIRTUAL;
ALTER TABLE series ADD COLUMN age_min INTEGER GENERATED ALWAYS AS (
    CASE
        WHEN age_rating IS NULL THEN NULL
        WHEN ltrim(lower(trim(age_rating)), 'abcdefghijklmnopqrstuvwxyz -:') GLOB '[0-9]*'
            THEN CAST(ltrim(lower(trim(age_rating)), 'abcdefghijklmnopqrstuvwxyz -:') AS INTEGER)
        WHEN lower(trim(age_rating)) IN ('everyone', 'e', 'g', 'all ages', 'early childhood', 'kids to adults') THEN 0
        WHEN lower(trim(age_rating)) IN ('pg') THEN 8
        WHEN lower(trim(age_rating)) IN ('teen', 't') THEN 13
        WHEN lower(trim(age_rating)) IN ('m', 'mature') THEN 17
        WHEN lower(trim(age_rating)) IN ('adult', 'adults only', 'r', 'x', 'explicit') THEN 18
        ELSE NULL
    END
) VIRTUAL;
