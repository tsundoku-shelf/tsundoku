-- Naming files of downloads once their metadata is known (organise.Settle).
--   named_path    the absolute path Tsundoku itself gave the file when it imported or named it; NULL for files
--                 it did not place. A book whose path differs was moved by somebody else and is left alone.
--   naming_since  unix seconds of the import while the name still has to settle, else NULL.
ALTER TABLE books ADD COLUMN named_path TEXT;
ALTER TABLE books ADD COLUMN naming_since INTEGER;
CREATE INDEX idx_books_naming ON books(library_id) WHERE naming_since IS NOT NULL;
