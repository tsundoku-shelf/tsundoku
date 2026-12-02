-- Single sign-on: accounts at an OpenID Connect provider linked to Tsundoku users.
-- Users created through SSO have an empty password_hash and cannot sign in with a password.
CREATE TABLE user_identities (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    issuer        TEXT NOT NULL,
    subject       TEXT NOT NULL,  -- the provider's stable user id ("sub"), never the e-mail
    email         TEXT,           -- for display only
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    last_login_at TEXT,
    UNIQUE (issuer, subject)
);
CREATE INDEX idx_user_identities_user ON user_identities(user_id);
