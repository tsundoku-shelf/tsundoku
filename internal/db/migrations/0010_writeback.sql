-- Writing metadata back into files (stage 6). See docs/metadata.md, "Writing metadata to files".

-- Libraries in mode 'managed' write metadata into their EPUB and CBZ files and series.nfo / author.nfo
-- files, unless an admin switches it off here. Libraries in mode 'readonly' are never written.
ALTER TABLE libraries ADD COLUMN writeback INTEGER NOT NULL DEFAULT 1;

-- What Tsundoku last knew about the embedded metadata of a file it wrote (or checked):
--   writeback_spec  hash of the metadata we want in the file. If it is unchanged and the file's size and
--                   modification time are those in this row, there is nothing to do, not even opening the file.
--   writeback_fp    media.Fingerprint of the metadata as read back from the file we wrote. When the scanner
--                   reads the file again and gets this fingerprint, the change is our own: the database is
--                   authoritative and field origins stay as they are.
ALTER TABLE books ADD COLUMN writeback_spec TEXT;
ALTER TABLE books ADD COLUMN writeback_fp TEXT;

-- SHA-1 of the series.nfo we wrote last. When the scanner finds that exact content (a changed
-- modification time alone, a forced scan), it does not read the values as NFO values again.
ALTER TABLE series ADD COLUMN nfo_hash TEXT;

-- The job queue gets a third kind, 'writeback', and a flag for a request that arrived while the job ran.
-- SQLite cannot change a CHECK constraint, so the table is rebuilt.
DROP TRIGGER series_metadata_cleanup;
DROP TRIGGER books_metadata_cleanup;
CREATE TABLE metadata_jobs_new (
    id          INTEGER PRIMARY KEY,
    kind        TEXT NOT NULL CHECK (kind IN ('match', 'refresh', 'writeback')),
    target_type TEXT NOT NULL CHECK (target_type IN ('series', 'book')),
    target_id   INTEGER NOT NULL,
    state       TEXT NOT NULL DEFAULT 'queued' CHECK (state IN ('queued', 'running', 'failed')),
    priority    INTEGER NOT NULL DEFAULT 0,
    attempts    INTEGER NOT NULL DEFAULT 0,
    not_before  INTEGER NOT NULL DEFAULT 0, -- unix seconds
    last_error  TEXT,
    -- writeback only: changed again while running, so it runs once more when it is done
    dirty       INTEGER NOT NULL DEFAULT 0,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (target_type, target_id)
);
INSERT INTO metadata_jobs_new (id, kind, target_type, target_id, state, priority, attempts, not_before, last_error, created_at)
    SELECT id, kind, target_type, target_id, state, priority, attempts, not_before, last_error, created_at FROM metadata_jobs;
DROP TABLE metadata_jobs;
ALTER TABLE metadata_jobs_new RENAME TO metadata_jobs;
CREATE INDEX idx_metadata_jobs_queue ON metadata_jobs(priority DESC, not_before, id) WHERE state = 'queued';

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
