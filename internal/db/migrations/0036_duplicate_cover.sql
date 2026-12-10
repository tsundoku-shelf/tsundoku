-- Duplicate covers inside a file. See docs/scanning.md#duplicate-covers.
--   books.duplicate_cover  NULL: not checked (new, changed or never looked at); '': checked, nothing found;
--                          otherwise the finding as JSON ({"level", "action", "pages", "keep"}).
--   conversions.kind       'convert' for a format conversion; 'cover' for the removal of a duplicate cover,
--                          recorded in the same history (the file keeps its format, source_path = output_path).
ALTER TABLE books ADD COLUMN duplicate_cover TEXT;
ALTER TABLE conversions ADD COLUMN kind TEXT NOT NULL DEFAULT 'convert';
CREATE INDEX idx_books_duplicate_cover ON books(library_id) WHERE duplicate_cover IS NOT NULL AND duplicate_cover <> '';
