-- Cover colours and series pictures (banners) for the shelf and the series page.

-- The dominant, vibrant colour of a book's cover as "#rrggbb", computed once when the cover is stored.
-- NULL: not computed yet (filled in at startup); '': no cover or no usable colour.
ALTER TABLE books ADD COLUMN cover_color TEXT;

-- The series picture: a wide image from the series folder (banner.*, fanart.*, background.*) or from AniList.
-- banner_source is '' (none), 'file' or the id of the provider; banner_mtime is the file's modification time
-- (to notice changes on a scan), banner_url the provider URL that was downloaded last (so a refresh does not
-- download it again), banner_version a Unix timestamp that busts the browser cache (0: no picture).
ALTER TABLE series ADD COLUMN banner_source TEXT NOT NULL DEFAULT '';
ALTER TABLE series ADD COLUMN banner_mtime INTEGER;
ALTER TABLE series ADD COLUMN banner_url TEXT;
ALTER TABLE series ADD COLUMN banner_version INTEGER NOT NULL DEFAULT 0;
