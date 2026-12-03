-- App passwords: one secret per device or app, for clients that cannot do passkeys, TOTP or SSO
-- (OPDS readers, Kobo devices). See docs/authentication.md.
CREATE TABLE app_passwords (
    id           INTEGER PRIMARY KEY,
    user_id      INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL CHECK (kind IN ('opds', 'kobo')),
    name         TEXT NOT NULL,
    -- SHA-256 of the secret; the secret itself is shown once and never stored.
    token_hash   BLOB NOT NULL UNIQUE,
    -- Last 4 characters of the secret, so a user can tell their entries apart.
    hint         TEXT NOT NULL DEFAULT '',
    created_at   TEXT NOT NULL DEFAULT (datetime('now')),
    last_used_at TEXT,
    last_ip      TEXT NOT NULL DEFAULT ''
);
CREATE INDEX idx_app_passwords_user ON app_passwords(user_id);

-- Optional library restriction (used for Kobo devices). No rows means every library the user may see.
CREATE TABLE app_password_libraries (
    app_password_id INTEGER NOT NULL REFERENCES app_passwords(id) ON DELETE CASCADE,
    library_id      INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    PRIMARY KEY (app_password_id, library_id)
);
