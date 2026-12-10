-- Localized volumes: the volumes of a series that providers list, in the language of the series.

-- The language (ISO 639-1) a provider gave the volume, empty if it did not say.
ALTER TABLE series_known_volumes ADD COLUMN language TEXT NOT NULL DEFAULT '';

-- Result of the extra lookup per volume that is not in the library (a book search for the volume in the
-- language of the series). Kept apart from series_known_volumes, which is replaced whenever a metadata job
-- reads the series. A row with an empty title records a lookup that found nothing, so it is not repeated
-- before checked_at is old enough.
CREATE TABLE series_volume_lookups (
    series_id     INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    number        REAL NOT NULL,
    language      TEXT NOT NULL DEFAULT '', -- language the lookup was made for
    title         TEXT NOT NULL DEFAULT '',
    release_date  TEXT NOT NULL DEFAULT '',
    isbn          TEXT NOT NULL DEFAULT '',
    cover_url     TEXT NOT NULL DEFAULT '',
    provider      TEXT NOT NULL DEFAULT '', -- where the title came from
    checked_at    TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (series_id, number)
) WITHOUT ROWID;
