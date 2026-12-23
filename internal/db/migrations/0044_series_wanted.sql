-- Series created from the request search, kept without books: 1 by staff, 2 by a reader (see docs/requests.md).
ALTER TABLE series ADD COLUMN wanted INTEGER NOT NULL DEFAULT 0;
