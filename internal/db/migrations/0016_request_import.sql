-- Requests, stage 4: importing finished downloads into a library. See docs/requests.md.
--
-- Which managed library receives the imports of a media type. No row: the only managed library of
-- that kind, if there is exactly one.
CREATE TABLE request_import_targets (
    media_type TEXT PRIMARY KEY CHECK (media_type IN ('book', 'manga', 'comic')),
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE
);

-- Take the download out of its client once it is imported. On for usenet, off for torrents (they keep seeding).
ALTER TABLE download_clients ADD COLUMN remove_after_import INTEGER NOT NULL DEFAULT 0;
UPDATE download_clients SET remove_after_import = 1 WHERE protocol = 'usenet';

-- The volume or book the import created, next to series_id (the series it belongs to).
ALTER TABLE requests ADD COLUMN book_id INTEGER REFERENCES books(id) ON DELETE SET NULL;
