-- Manual series membership and deleting books. See docs/scanning.md, "Managing books by hand".

-- 1 when a person put the book into a series (or took it out), with a volume number. The scanner keeps
-- series_id and number of such a book as they are, also when the file is read again by a forced scan.
ALTER TABLE books ADD COLUMN series_manual INTEGER NOT NULL DEFAULT 0;

-- Files of read-only libraries that a person deleted from Tsundoku. The files stay on disk; the scanner
-- does not add them again, found by path or, if the file was renamed, by its fingerprint (size plus first
-- and last 64 KiB, as in books.file_hash).
CREATE TABLE book_exclusions (
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path        TEXT NOT NULL,
    file_hash   TEXT,
    title       TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (library_id, path)
);
CREATE INDEX idx_book_exclusions_hash ON book_exclusions(library_id, file_hash);
