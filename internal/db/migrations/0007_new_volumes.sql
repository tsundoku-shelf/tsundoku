-- Speeds up "new volumes": the earliest created_at of a series' books.
CREATE INDEX idx_books_series_created ON books(series_id, created_at);
