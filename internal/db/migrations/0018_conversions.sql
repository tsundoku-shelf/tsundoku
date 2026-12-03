-- Format conversion, stage 1. See docs/conversion.md.

-- convert_pdf: convert PDF files into the library's target format too (results are poor for books, so it
--   is off by default). originals_keep_days: how long the original of a converted file is kept in
--   <data dir>/originals; 0 deletes it right after a validated conversion, -1 keeps it for ever.
ALTER TABLE libraries ADD COLUMN convert_pdf INTEGER NOT NULL DEFAULT 0;
ALTER TABLE libraries ADD COLUMN originals_keep_days INTEGER NOT NULL DEFAULT 30;

-- One row per conversion job; the table is the queue. A book keeps its id (and with it progress,
-- metadata and request links) when its file is converted; book_id is NULL only if the book is gone.
--   source_path    the file that is converted (absolute)
--   source_format  epub, kepub, mobi, azw3, pdf, cbr, cb7 ...
--   target_format  epub, kepub or cbz
--   status         queued -> running -> done | failed; a done job becomes restored when the original was put back
--   backup_path    where the original is kept ('' if it was not kept or the backup has expired)
--   output_path    the converted file in the library
CREATE TABLE conversions (
    id            INTEGER PRIMARY KEY,
    book_id       INTEGER REFERENCES books(id) ON DELETE SET NULL,
    library_id    INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    source_path   TEXT NOT NULL,
    source_format TEXT NOT NULL,
    target_format TEXT NOT NULL,
    status        TEXT NOT NULL DEFAULT 'queued' CHECK (status IN ('queued', 'running', 'done', 'failed', 'restored')),
    error         TEXT NOT NULL DEFAULT '',
    backup_path   TEXT NOT NULL DEFAULT '',
    output_path   TEXT NOT NULL DEFAULT '',
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    started_at    TEXT,
    finished_at   TEXT
);
CREATE INDEX idx_conversions_status ON conversions(status, library_id);
CREATE INDEX idx_conversions_book ON conversions(book_id);
-- At most one active job per book.
CREATE UNIQUE INDEX idx_conversions_active_book ON conversions(book_id)
    WHERE status IN ('queued', 'running') AND book_id IS NOT NULL;
