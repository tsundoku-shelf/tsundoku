-- A librarian or admin can mark a series as complete: whatever the providers list beyond the books in the
-- library (companion books, prequels, a stale volume count) is then no gap, and the series is not watched.
ALTER TABLE series ADD COLUMN marked_complete INTEGER NOT NULL DEFAULT 0;
