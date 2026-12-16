-- Hand-kept volume list: what staff entered for the volumes of a series. Kept apart from
-- series_known_volumes and series_volume_lookups, which are replaced whenever a metadata job reads the series,
-- so hand data survives every metadata run and rescan. Volumes that are in the library are edited in the
-- book itself (manual, locked fields), not here.
--
-- A row stores only overrides: an empty title, author or release_date means "take what the providers say".
-- A row with no override that is neither hidden nor added is deleted by the application.
CREATE TABLE series_manual_volumes (
    series_id     INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    number        REAL NOT NULL,
    title         TEXT NOT NULL DEFAULT '',
    author        TEXT NOT NULL DEFAULT '', -- names separated by ", "
    release_date  TEXT NOT NULL DEFAULT '', -- YYYY, YYYY-MM or YYYY-MM-DD
    hidden        INTEGER NOT NULL DEFAULT 0, -- 1: a provider volume that is wrong (box set, ...); not listed, never missing
    added         INTEGER NOT NULL DEFAULT 0, -- 1: a volume added by hand, not listed by a provider; counts as known
    updated_at    TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (series_id, number)
) WITHOUT ROWID;
