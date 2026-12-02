-- Where a value came from. metadata_field_sources used to hold only providers; a row now also records
-- values written by series.nfo or by a person, so the UI can show the origin of every field.
--   provider  written by a metadata provider (column provider); replaced when the merge decides so.
--             An empty provider means "replaceable by any provider" (a title reset to the folder name).
--   nfo       read from series.nfo; never replaced by a provider
--   manual    edited in the UI; never replaced by a provider
--   file      reserved. A non-empty value without any row is treated as read from the files by the
--             scanner (embedded metadata, folder or file name).
-- Only 'provider' rows take part in the merge as owners; the other kinds are "local" like no row.
ALTER TABLE metadata_field_sources ADD COLUMN kind TEXT NOT NULL DEFAULT 'provider'
    CHECK (kind IN ('provider', 'file', 'nfo', 'manual'));
