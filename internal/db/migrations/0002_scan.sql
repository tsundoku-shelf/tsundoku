-- Library scanning: everything the scanner needs to map files on disk to
-- authors, series and volumes, and to rescan incrementally.

ALTER TABLE libraries ADD COLUMN last_scan_at TEXT;

-- Authors get the fields from author.nfo.
ALTER TABLE authors ADD COLUMN biography TEXT;
ALTER TABLE authors ADD COLUMN born TEXT;
ALTER TABLE authors ADD COLUMN died TEXT;
ALTER TABLE authors ADD COLUMN website TEXT;
-- Modification time (unix ns) of the author.nfo last applied, so unchanged NFOs are not re-read.
ALTER TABLE authors ADD COLUMN nfo_mtime INTEGER;

-- A series is identified within its library by scan_key: the series folder relative to the library
-- root (e.g. 'Terry Pratchett/Discworld'), or 'meta:<author>/<title>' for books that only name their
-- series in embedded metadata.
ALTER TABLE series ADD COLUMN scan_key TEXT;
ALTER TABLE series ADD COLUMN folder TEXT;     -- absolute path of the series folder, if any
ALTER TABLE series ADD COLUMN author_id INTEGER REFERENCES authors(id) ON DELETE SET NULL;
ALTER TABLE series ADD COLUMN year INTEGER;
ALTER TABLE series ADD COLUMN publisher TEXT;
ALTER TABLE series ADD COLUMN status TEXT;
ALTER TABLE series ADD COLUMN language TEXT;
ALTER TABLE series ADD COLUMN reading_direction TEXT;
ALTER TABLE series ADD COLUMN age_rating TEXT;
ALTER TABLE series ADD COLUMN total_volumes INTEGER;
ALTER TABLE series ADD COLUMN nfo_mtime INTEGER;
-- Series cover from cover.jpg/folder.jpg/poster.jpg in the series folder, else the first volume's.
ALTER TABLE series ADD COLUMN cover_mtime INTEGER;
CREATE UNIQUE INDEX idx_series_scan_key ON series(library_id, scan_key);

-- Genres/tags and provider IDs for series, filled from series.nfo (and later from providers).
CREATE TABLE series_tags (
    series_id   INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    kind        TEXT NOT NULL CHECK (kind IN ('genre', 'tag')),
    value       TEXT NOT NULL,
    PRIMARY KEY (series_id, kind, value)
);
CREATE TABLE series_provider_ids (
    series_id   INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    provider    TEXT NOT NULL,
    value       TEXT NOT NULL,
    PRIMARY KEY (series_id, provider)
);
CREATE TABLE series_locked_fields (
    series_id   INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    field       TEXT NOT NULL,
    PRIMARY KEY (series_id, field)
);

-- Per-file metadata read from the file itself (OPF, ComicInfo.xml, MOBI EXTH, PDF info).
ALTER TABLE books ADD COLUMN mtime INTEGER;          -- file modification time, unix ns
ALTER TABLE books ADD COLUMN summary TEXT;
ALTER TABLE books ADD COLUMN year INTEGER;
ALTER TABLE books ADD COLUMN release_date TEXT;
ALTER TABLE books ADD COLUMN publisher TEXT;
ALTER TABLE books ADD COLUMN language TEXT;
ALTER TABLE books ADD COLUMN isbn TEXT;
ALTER TABLE books ADD COLUMN age_rating TEXT;
ALTER TABLE books ADD COLUMN has_cover INTEGER NOT NULL DEFAULT 0;
-- Set when the file could not be read; the file stays listed so it can be fixed or converted.
ALTER TABLE books ADD COLUMN scan_error TEXT;
CREATE INDEX idx_books_hash ON books(library_id, file_hash);
