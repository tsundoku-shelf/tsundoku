-- Author pages and author lists look up the works of an author: by author_id, which the primary keys
-- (book_id/series_id first) cannot serve.
CREATE INDEX idx_book_authors_author ON book_authors(author_id);
CREATE INDEX idx_series_authors_author ON series_authors(author_id);
CREATE INDEX idx_series_author ON series(author_id);
