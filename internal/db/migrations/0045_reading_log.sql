-- The reading log behind the home page: in which hours a user read, and which books they finished.
-- Times are UTC; the hour is 'YYYY-MM-DD HH'.
CREATE TABLE reading_hours (
    user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    hour    TEXT NOT NULL,
    PRIMARY KEY (user_id, hour)
) WITHOUT ROWID;

-- A finish outlives its book: it still counts after the book is gone.
CREATE TABLE reading_finishes (
    id          INTEGER PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id     INTEGER REFERENCES books(id) ON DELETE SET NULL,
    finished_at TEXT NOT NULL
);
CREATE INDEX idx_reading_finishes_user ON reading_finishes(user_id, book_id, finished_at);
-- For the foreign key when a book is deleted.
CREATE INDEX idx_reading_finishes_book_id ON reading_finishes(book_id);

-- Start the log from the stored progress. An empty locator means a volume was only ticked as read.
INSERT INTO reading_finishes (user_id, book_id, finished_at)
    SELECT user_id, book_id, updated_at FROM read_progress WHERE completed = 1 AND locator <> '';
INSERT OR IGNORE INTO reading_hours (user_id, hour)
    SELECT user_id, substr(updated_at, 1, 13) FROM read_progress WHERE percent > 0 AND locator <> '';

-- Sections of the home page the user has hidden: ids separated by spaces.
ALTER TABLE users ADD COLUMN home_hidden TEXT NOT NULL DEFAULT '';
