-- Second factors: passkeys (WebAuthn), TOTP and recovery codes.

-- Random WebAuthn user handle (64 bytes), created when the user registers their first passkey.
-- Authenticators store it; it must not contain anything personal, so it is not the user id.
ALTER TABLE users ADD COLUMN webauthn_handle BLOB;
CREATE UNIQUE INDEX idx_users_webauthn_handle ON users(webauthn_handle);

CREATE TABLE passkeys (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    credential_id BLOB NOT NULL UNIQUE,
    name          TEXT NOT NULL,
    -- The WebAuthn credential record as JSON, encrypted (see internal/secrets).
    record        BLOB NOT NULL,
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    last_used_at  TEXT
);
CREATE INDEX idx_passkeys_user ON passkeys(user_id);

CREATE TABLE totp (
    user_id    INTEGER PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    secret     BLOB NOT NULL,             -- encrypted
    confirmed  INTEGER NOT NULL DEFAULT 0, -- 0 until the user entered a first code
    -- Last accepted time step, so a code cannot be used twice.
    last_step  INTEGER NOT NULL DEFAULT 0,
    created_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE recovery_codes (
    id        INTEGER PRIMARY KEY,
    user_id   INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    code_hash BLOB NOT NULL,               -- SHA-256 of the normalized code
    used_at   TEXT
);
CREATE INDEX idx_recovery_codes_user ON recovery_codes(user_id);
