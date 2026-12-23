-- The page count is derived from the file, it is no metadata field any more.
-- page_count_source: NULL = not read from the file yet (the server does that in the background),
-- 'file' = counted, 'estimate' = estimated, '' = looked at, cannot be determined.
ALTER TABLE books ADD COLUMN page_count_source TEXT;

-- The scanner counted the pages of comics and PDFs; keep those that no provider or person changed.
UPDATE books SET page_count_source = 'file'
WHERE format IN ('cbz', 'cbr', 'cb7', 'pdf') AND page_count IS NOT NULL
  AND NOT EXISTS (SELECT 1 FROM metadata_field_sources s WHERE s.target_type = 'book' AND s.target_id = books.id
                  AND lower(replace(replace(s.field, '_', ''), '-', '')) IN ('pagecount', 'pages'));

DELETE FROM metadata_field_sources WHERE lower(replace(replace(field, '_', ''), '-', '')) IN ('pagecount', 'pages');
DELETE FROM book_locked_fields WHERE lower(replace(replace(field, '_', ''), '-', '')) IN ('pagecount', 'pages');
