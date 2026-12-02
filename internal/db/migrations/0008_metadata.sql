-- Automatic metadata: provider configuration, response cache, match state, field ownership and the
-- persistent job queue. See docs/metadata.md.

-- One row per provider that was ever configured. Providers without a row are disabled.
CREATE TABLE metadata_providers (
    id          TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL DEFAULT 0,
    -- API key or token, sealed with internal/secrets (context "metadata:<id>"). Never returned by the API.
    credentials BLOB,
    -- JSON object: rate limit and cache overrides plus provider specific options.
    settings    TEXT NOT NULL DEFAULT '{}',
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Order in which providers are consulted per media type; the first non-empty value of a field wins.
-- Providers missing here are consulted after the listed ones, in registration order.
CREATE TABLE metadata_provider_priority (
    media_type  TEXT NOT NULL CHECK (media_type IN ('book', 'manga', 'comic')),
    provider    TEXT NOT NULL,
    position    INTEGER NOT NULL,
    PRIMARY KEY (media_type, provider)
);
CREATE INDEX idx_metadata_priority_position ON metadata_provider_priority(media_type, position);

-- HTTP responses of providers. cache_key is a SHA-256 over method, normalized URL (without secret
-- parameters) and body; credentials are never part of it.
CREATE TABLE metadata_cache (
    provider    TEXT NOT NULL,
    cache_key   TEXT NOT NULL,
    body        BLOB NOT NULL,
    status      INTEGER NOT NULL,
    fetched_at  INTEGER NOT NULL, -- unix seconds
    expires_at  INTEGER NOT NULL, -- unix seconds
    PRIMARY KEY (provider, cache_key)
);
CREATE INDEX idx_metadata_cache_expires ON metadata_cache(expires_at);

-- Provider IDs and locked fields of single volumes, like series_provider_ids / series_locked_fields.
CREATE TABLE book_provider_ids (
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    provider    TEXT NOT NULL,
    value       TEXT NOT NULL,
    PRIMARY KEY (book_id, provider)
);
CREATE TABLE book_locked_fields (
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    field       TEXT NOT NULL,
    PRIMARY KEY (book_id, field)
);

-- Authors of a series with their role (writer, artist, ...), like book_authors.
CREATE TABLE series_authors (
    series_id   INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    author_id   INTEGER NOT NULL REFERENCES authors(id) ON DELETE CASCADE,
    role        TEXT NOT NULL DEFAULT 'author',
    PRIMARY KEY (series_id, author_id, role)
);

ALTER TABLE series ADD COLUMN original_title TEXT;
ALTER TABLE series ADD COLUMN alt_titles TEXT; -- JSON array of strings

-- NULL until a metadata job ran for the entry; afterwards the time of the last run. "Needs a match"
-- and "stale" are range scans on these indexes.
ALTER TABLE series ADD COLUMN metadata_refreshed_at TEXT;
ALTER TABLE books ADD COLUMN metadata_refreshed_at TEXT;
CREATE INDEX idx_series_metadata_refresh ON series(library_id, metadata_refreshed_at);
CREATE INDEX idx_books_metadata_refresh ON books(library_id, metadata_refreshed_at);
-- URL of the cover a provider delivered, so an unchanged cover is not downloaded again.
ALTER TABLE series ADD COLUMN cover_url TEXT;
ALTER TABLE books ADD COLUMN cover_url TEXT;

-- Match state per entry and provider. target_type is 'series' or 'book'. library_id is stored here
-- so the review list of a library is one index range scan (idx_metadata_matches_review).
--   auto       found by the matcher, clear winner
--   confirmed  chosen by a person, or pinned by an ID from series.nfo / the file
--   pending    candidates found but no clear winner; waits for review (candidates holds the list)
--   rejected   a person said "none of these"; never searched automatically again
--   none       nothing similar found
CREATE TABLE metadata_matches (
    target_type TEXT NOT NULL CHECK (target_type IN ('series', 'book')),
    target_id   INTEGER NOT NULL,
    provider    TEXT NOT NULL,
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    external_id TEXT,
    score       REAL,
    status      TEXT NOT NULL CHECK (status IN ('auto', 'confirmed', 'pending', 'rejected', 'none')),
    candidates  TEXT, -- JSON array, only for 'pending'
    matched_at  TEXT,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (target_type, target_id, provider)
) WITHOUT ROWID;
CREATE INDEX idx_metadata_matches_review ON metadata_matches(library_id, target_type, target_id, provider)
    WHERE status = 'pending';

-- Which fields were written by a provider. A field with a non-empty value and no row here comes from
-- the files, series.nfo or a manual edit and is never overwritten by a provider. The scanner removes
-- the rows of fields it writes itself.
CREATE TABLE metadata_field_sources (
    target_type TEXT NOT NULL CHECK (target_type IN ('series', 'book')),
    target_id   INTEGER NOT NULL,
    field       TEXT NOT NULL,
    provider    TEXT NOT NULL,
    PRIMARY KEY (target_type, target_id, field)
) WITHOUT ROWID;

-- Persistent job queue; at most one job per entry.
CREATE TABLE metadata_jobs (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('match', 'refresh')),
    target_type TEXT NOT NULL CHECK (target_type IN ('series', 'book')),
    target_id   INTEGER NOT NULL,
    state       TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'failed')),
    priority    INTEGER NOT NULL DEFAULT 0, -- requests from people (10) go before bulk jobs (0, -1)
    attempts    INTEGER NOT NULL DEFAULT 0,
    not_before  INTEGER NOT NULL DEFAULT 0, -- unix seconds
    last_error  TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (target_type, target_id)
);
CREATE INDEX idx_metadata_jobs_queue ON metadata_jobs(priority DESC, not_before, id) WHERE state = 'queued';

-- Rows that point at an entry without a foreign key go with the entry.
CREATE TRIGGER series_metadata_cleanup AFTER DELETE ON series BEGIN
    DELETE FROM metadata_matches WHERE target_type = 'series' AND target_id = old.id;
    DELETE FROM metadata_field_sources WHERE target_type = 'series' AND target_id = old.id;
    DELETE FROM metadata_jobs WHERE target_type = 'series' AND target_id = old.id;
END;
CREATE TRIGGER books_metadata_cleanup AFTER DELETE ON books BEGIN
    DELETE FROM metadata_matches WHERE target_type = 'book' AND target_id = old.id;
    DELETE FROM metadata_field_sources WHERE target_type = 'book' AND target_id = old.id;
    DELETE FROM metadata_jobs WHERE target_type = 'book' AND target_id = old.id;
END;
