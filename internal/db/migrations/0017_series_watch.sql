-- Requests, stage 5: missing volumes and watched series. See docs/requests.md.

-- Volumes of a series that providers know of, with the release date where they have one. Replaced
-- whenever a metadata job reads the series from its providers (the first provider in priority order
-- that knows a number wins). number is the volume or issue number (decimals such as 10.5 are possible).
CREATE TABLE series_known_volumes (
    series_id     INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    number        REAL NOT NULL,
    release_date  TEXT NOT NULL DEFAULT '', -- YYYY, YYYY-MM or YYYY-MM-DD; empty if unknown
    provider      TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (series_id, number)
) WITHOUT ROWID;

-- When a metadata job last read the volume information of the series from its providers (NULL: never).
ALTER TABLE series ADD COLUMN volumes_checked_at TEXT;

-- Series whose new volumes are requested automatically.
--   user_id          who switched it on; the requests of the watcher are filed in this name
--   baseline         the highest volume number that existed when watching began, or NULL while the series has no
--                    volume information yet (the first check then sets it). Only volumes above it are fetched.
--   last_refresh_at  when the watcher last queued a metadata refresh for the series
CREATE TABLE series_watch (
    series_id       INTEGER PRIMARY KEY REFERENCES series(id) ON DELETE CASCADE,
    user_id         INTEGER REFERENCES users(id) ON DELETE SET NULL,
    baseline        REAL,
    last_refresh_at TEXT,
    created_at      TEXT NOT NULL DEFAULT (datetime('now'))
);
