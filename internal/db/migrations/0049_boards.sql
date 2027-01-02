-- Boards: named shelves a user fills with series, single volumes and standalone books of any library.
-- name_key is the name folded for comparing (see boardNameKey): SQLite's NOCASE only knows ASCII, and
-- "Ä" and "ä" are the same name.
CREATE TABLE boards (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name        TEXT NOT NULL,
    name_key    TEXT NOT NULL,
    position    INTEGER NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    UNIQUE (user_id, name_key)
);
-- An entry is a series or a book (a volume of a series or a standalone one).
CREATE TABLE board_items (
    id          INTEGER PRIMARY KEY,
    board_id    INTEGER NOT NULL REFERENCES boards(id) ON DELETE CASCADE,
    series_id   INTEGER REFERENCES series(id) ON DELETE CASCADE,
    book_id     INTEGER REFERENCES books(id) ON DELETE CASCADE,
    position    INTEGER NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    CHECK ((series_id IS NULL) <> (book_id IS NULL)),
    UNIQUE (board_id, series_id),
    UNIQUE (board_id, book_id)
);
-- For the cascades when a series or book is deleted.
CREATE INDEX idx_board_items_series ON board_items(series_id);
CREATE INDEX idx_board_items_book ON board_items(book_id);
