-- Per-user shelf preference: show all volumes of a book series equally tall.
ALTER TABLE users ADD COLUMN even_spines INTEGER NOT NULL DEFAULT 0;
