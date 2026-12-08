-- Library search: one FTS5 index over series and books.
--
-- Rowid scheme: series id * 2 for a series, book id * 2 + 1 for a book (so one MATCH finds both kinds).
-- Columns, weighted by bm25 in the query:
--   title   the series/book title
--   alt     series: original and alternative titles; book: the title of its series
--   people  series: authors; book: authors
--   extra   series: genres, tags, publisher; book: ISBN (as written and digits only), publisher
-- The tokenizer folds case and strips diacritics ("Tranen" finds "Tränen" and the other way round); the
-- prefix indexes make "dra" find "Dragon" without scanning every term.
CREATE VIRTUAL TABLE search_fts USING fts5(
    title, alt, people, extra,
    tokenize = "unicode61 remove_diacritics 2",
    prefix = '2 3'
);

-- What the index holds for one series / one book. The triggers below refresh a row from these views; both are
-- keyed by id so a refresh only reads the affected entry.
CREATE VIEW search_series_doc AS
SELECT s.id AS id,
       s.title AS title,
       trim(COALESCE(s.original_title, '') || ' ' ||
            CASE WHEN json_valid(s.alt_titles)
                 THEN COALESCE((SELECT group_concat(j.value, ' ') FROM json_each(s.alt_titles) j WHERE j.type = 'text'), '')
                 ELSE '' END) AS alt,
       COALESCE((SELECT group_concat(n.name, ' ') FROM (
                    SELECT a.name AS name FROM authors a WHERE a.id = s.author_id
                    UNION
                    SELECT a.name FROM series_authors sa JOIN authors a ON a.id = sa.author_id WHERE sa.series_id = s.id
                ) n), '') AS people,
       trim(COALESCE((SELECT group_concat(t.value, ' ') FROM series_tags t WHERE t.series_id = s.id), '') || ' ' ||
            COALESCE(s.publisher, '')) AS extra
FROM series s;

CREATE VIEW search_book_doc AS
SELECT b.id AS id,
       b.series_id AS series_id,
       b.title AS title,
       COALESCE((SELECT sr.title FROM series sr WHERE sr.id = b.series_id), '') AS alt,
       COALESCE((SELECT group_concat(n.name, ' ') FROM (
                    SELECT a.name AS name FROM book_authors ba JOIN authors a ON a.id = ba.author_id WHERE ba.book_id = b.id
                ) n), '') AS people,
       trim(COALESCE(b.isbn, '') || ' ' || replace(replace(COALESCE(b.isbn, ''), '-', ''), ' ', '') || ' ' ||
            COALESCE(b.publisher, '')) AS extra
FROM books b;

-- Initial fill.
INSERT INTO search_fts (rowid, title, alt, people, extra)
SELECT id * 2, title, alt, people, extra FROM search_series_doc;
INSERT INTO search_fts (rowid, title, alt, people, extra)
SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc;

-- Series.
CREATE TRIGGER search_series_ai AFTER INSERT ON series BEGIN
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = new.id;
END;
CREATE TRIGGER search_series_au AFTER UPDATE OF title, original_title, alt_titles, publisher, author_id ON series BEGIN
    DELETE FROM search_fts WHERE rowid = old.id * 2;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = new.id;
END;
-- The books of a series carry its title.
CREATE TRIGGER search_series_title_au AFTER UPDATE OF title ON series WHEN old.title IS NOT new.title BEGIN
    DELETE FROM search_fts WHERE rowid IN (SELECT id * 2 + 1 FROM books WHERE series_id = new.id);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE series_id = new.id;
END;
CREATE TRIGGER search_series_ad AFTER DELETE ON series BEGIN
    DELETE FROM search_fts WHERE rowid = old.id * 2;
END;

CREATE TRIGGER search_series_authors_ai AFTER INSERT ON series_authors BEGIN
    DELETE FROM search_fts WHERE rowid = new.series_id * 2;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = new.series_id;
END;
CREATE TRIGGER search_series_authors_ad AFTER DELETE ON series_authors BEGIN
    DELETE FROM search_fts WHERE rowid = old.series_id * 2;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = old.series_id;
END;
CREATE TRIGGER search_series_authors_au AFTER UPDATE ON series_authors BEGIN
    DELETE FROM search_fts WHERE rowid IN (old.series_id * 2, new.series_id * 2);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id IN (old.series_id, new.series_id);
END;

CREATE TRIGGER search_series_tags_ai AFTER INSERT ON series_tags BEGIN
    DELETE FROM search_fts WHERE rowid = new.series_id * 2;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = new.series_id;
END;
CREATE TRIGGER search_series_tags_ad AFTER DELETE ON series_tags BEGIN
    DELETE FROM search_fts WHERE rowid = old.series_id * 2;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id = old.series_id;
END;
CREATE TRIGGER search_series_tags_au AFTER UPDATE ON series_tags BEGIN
    DELETE FROM search_fts WHERE rowid IN (old.series_id * 2, new.series_id * 2);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc WHERE id IN (old.series_id, new.series_id);
END;

-- Books.
CREATE TRIGGER search_books_ai AFTER INSERT ON books BEGIN
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE id = new.id;
END;
CREATE TRIGGER search_books_au AFTER UPDATE OF title, isbn, publisher, series_id ON books BEGIN
    DELETE FROM search_fts WHERE rowid = old.id * 2 + 1;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE id = new.id;
END;
CREATE TRIGGER search_books_ad AFTER DELETE ON books BEGIN
    DELETE FROM search_fts WHERE rowid = old.id * 2 + 1;
END;

CREATE TRIGGER search_book_authors_ai AFTER INSERT ON book_authors BEGIN
    DELETE FROM search_fts WHERE rowid = new.book_id * 2 + 1;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE id = new.book_id;
END;
CREATE TRIGGER search_book_authors_ad AFTER DELETE ON book_authors BEGIN
    DELETE FROM search_fts WHERE rowid = old.book_id * 2 + 1;
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE id = old.book_id;
END;
CREATE TRIGGER search_book_authors_au AFTER UPDATE ON book_authors BEGIN
    DELETE FROM search_fts WHERE rowid IN (old.book_id * 2 + 1, new.book_id * 2 + 1);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc WHERE id IN (old.book_id, new.book_id);
END;

-- A renamed author changes every entry they are credited on.
CREATE TRIGGER search_authors_au AFTER UPDATE OF name ON authors WHEN old.name IS NOT new.name BEGIN
    DELETE FROM search_fts WHERE rowid IN (
        SELECT book_id * 2 + 1 FROM book_authors WHERE author_id = new.id
        UNION SELECT series_id * 2 FROM series_authors WHERE author_id = new.id
        UNION SELECT id * 2 FROM series WHERE author_id = new.id);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2 + 1, title, alt, people, extra FROM search_book_doc
    WHERE id IN (SELECT book_id FROM book_authors WHERE author_id = new.id);
    INSERT INTO search_fts (rowid, title, alt, people, extra)
    SELECT id * 2, title, alt, people, extra FROM search_series_doc
    WHERE id IN (SELECT series_id FROM series_authors WHERE author_id = new.id
                 UNION SELECT id FROM series WHERE author_id = new.id);
END;
