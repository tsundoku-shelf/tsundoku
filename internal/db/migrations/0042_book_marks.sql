-- Bookmarks and notes of a user in a book. The id is a UUID made by the client, so that a change made
-- offline can be sent again without creating a second mark.
CREATE TABLE book_marks (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    id          TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('bookmark', 'note')),
    locator     TEXT NOT NULL,            -- EPUB CFI or page number
    percent     REAL NOT NULL,
    label       TEXT NOT NULL DEFAULT '', -- chapter name
    quote       TEXT NOT NULL DEFAULT '', -- marked passage
    text        TEXT NOT NULL DEFAULT '', -- the note
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at  TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (user_id, id)
);
CREATE INDEX idx_book_marks_book ON book_marks(user_id, book_id);
-- For the cascade when a book is deleted.
CREATE INDEX idx_book_marks_book_id ON book_marks(book_id);
