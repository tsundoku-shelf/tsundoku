-- Kobo sync: what each Kobo device (an app password of kind "kobo") has been sent.
-- Books that are no longer visible or eligible while still listed here become removals in the next
-- sync, and a book whose revision differs from the current one becomes a changed entitlement.
--
-- app_password_id references app_passwords(id) conceptually (that table comes from migration 0021),
-- deliberately without a foreign key here; rows must be deleted together with the app password.
-- book_id has no foreign key either: a book deleted from the library must still be reported to the
-- device as removed, and its Kobo ID is derived from book_id alone.
CREATE TABLE kobo_synced_books (
    app_password_id INTEGER NOT NULL,
    book_id         INTEGER NOT NULL,
    synced_at       TEXT NOT NULL DEFAULT (datetime('now')),
    last_modified   TEXT NOT NULL,            -- books.updated_at when it was sent
    revision        TEXT NOT NULL DEFAULT '', -- what makes the book "changed": updated_at, size and mtime
    PRIMARY KEY (app_password_id, book_id)
);
CREATE INDEX idx_kobo_synced_book ON kobo_synced_books(book_id);
