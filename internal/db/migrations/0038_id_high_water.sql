-- Never reuse the id of a deleted book or series.
-- books.id and series.id are INTEGER PRIMARY KEY without AUTOINCREMENT, so SQLite hands the id of a deleted
-- last row to the next insert. Many things outlive a row and are keyed by its id alone: cover URLs
-- (/api/v1/books/{id}/cover, browser and service-worker caches), kobo_synced_books.book_id (deliberately
-- without a foreign key), offline downloads on clients. A reused id made a new book show the cover of a
-- deleted one. The tables cannot be rebuilt with AUTOINCREMENT here (dropping books would cascade through
-- the foreign keys), so the highest id ever seen is kept in id_high_water instead. The triggers keep it
-- current, and the inserts in internal/library choose their id above it (see db.NextBookID, db.NextSeriesID).
CREATE TABLE id_high_water (
    tbl     TEXT PRIMARY KEY,
    last_id INTEGER NOT NULL
) WITHOUT ROWID;

-- Seed from the rows that exist and from ids that are remembered without a foreign key.
INSERT INTO id_high_water (tbl, last_id) VALUES
    ('books', MAX(
        (SELECT COALESCE(MAX(id), 0) FROM books),
        (SELECT COALESCE(MAX(book_id), 0) FROM kobo_synced_books))),
    ('series', (SELECT COALESCE(MAX(id), 0) FROM series));

CREATE TRIGGER books_id_hw_ins AFTER INSERT ON books BEGIN
    UPDATE id_high_water SET last_id = MAX(last_id, new.id) WHERE tbl = 'books';
END;
CREATE TRIGGER books_id_hw_del AFTER DELETE ON books BEGIN
    UPDATE id_high_water SET last_id = MAX(last_id, old.id) WHERE tbl = 'books';
END;
CREATE TRIGGER series_id_hw_ins AFTER INSERT ON series BEGIN
    UPDATE id_high_water SET last_id = MAX(last_id, new.id) WHERE tbl = 'series';
END;
CREATE TRIGGER series_id_hw_del AFTER DELETE ON series BEGIN
    UPDATE id_high_water SET last_id = MAX(last_id, old.id) WHERE tbl = 'series';
END;
