-- Two more kinds of metadata_field_sources rows, written when a person takes provider values field by field:
--   pick  a provider value chosen by hand (column provider = that provider); providers never replace it.
--   keep  a provider value declined, the current value (possibly none) stays (column provider = the previous
--         owner of the value, or empty); providers never fill or replace the field.
-- The CHECK of the column cannot be changed in place, so the table is rebuilt.
DROP TRIGGER series_metadata_cleanup;
DROP TRIGGER books_metadata_cleanup;

CREATE TABLE metadata_field_sources_new (
    target_type TEXT NOT NULL CHECK (target_type IN ('series', 'book')),
    target_id   INTEGER NOT NULL,
    field       TEXT NOT NULL,
    provider    TEXT NOT NULL,
    kind        TEXT NOT NULL DEFAULT 'provider' CHECK (kind IN ('provider', 'file', 'nfo', 'manual', 'pick', 'keep')),
    PRIMARY KEY (target_type, target_id, field)
) WITHOUT ROWID;
INSERT INTO metadata_field_sources_new (target_type, target_id, field, provider, kind)
    SELECT target_type, target_id, field, provider, kind FROM metadata_field_sources;
DROP TABLE metadata_field_sources;
ALTER TABLE metadata_field_sources_new RENAME TO metadata_field_sources;

CREATE TRIGGER series_metadata_cleanup AFTER DELETE ON series BEGIN
    DELETE FROM metadata_matches WHERE target_type = 'series' AND target_id = old.id;
    DELETE FROM metadata_field_sources WHERE target_type = 'series' AND target_id = old.id;
    DELETE FROM metadata_jobs WHERE target_type = 'series' AND target_id = old.id;
END;
CREATE TRIGGER books_metadata_cleanup AFTER DELETE ON books BEGIN
    DELETE FROM metadata_matches WHERE target_type = 'book' AND target_id = old.id;
    DELETE FROM metadata_field_sources WHERE target_type = 'book' AND target_id = old.id;
    DELETE FROM metadata_jobs WHERE target_type = 'book' AND target_id = old.id;
END;
