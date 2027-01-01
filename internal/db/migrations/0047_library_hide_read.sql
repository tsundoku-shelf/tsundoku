-- "Hide read books" on the shelves, saved with the shelf order: per user and scope.
ALTER TABLE library_sort ADD COLUMN hide_read INTEGER NOT NULL DEFAULT 0;
