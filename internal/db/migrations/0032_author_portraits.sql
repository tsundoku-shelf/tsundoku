-- Author portraits. The picture itself is a JPEG in DATA_DIR/covers/authors/<id>.jpg (see library.AuthorPortraitPath).

-- Where it came from: '' (none), 'local' (author.jpg, folder.jpg, portrait.* in the author folder), 'upload'
-- (a librarian), or the id of a provider (wikipedia for Wikimedia Commons, openlibrary, anilist, comicvine).
-- A local file or an upload is never replaced by a lookup.
ALTER TABLE authors ADD COLUMN image_source TEXT NOT NULL DEFAULT '';
-- image_version is a Unix timestamp that busts the browser cache (0: no portrait); image_hash is the SHA-256 of
-- the stored JPEG; image_mtime is the modification time of the local file (or of the author.jpg Tsundoku wrote
-- itself), so a scan reads only changed files and does not mistake its own file for a local one.
ALTER TABLE authors ADD COLUMN image_hash TEXT;
ALTER TABLE authors ADD COLUMN image_version INTEGER NOT NULL DEFAULT 0;
ALTER TABLE authors ADD COLUMN image_mtime INTEGER;
-- The address a provider's picture was downloaded from, and the author's entry at that provider (Wikidata Q-id ...).
ALTER TABLE authors ADD COLUMN image_url TEXT;
ALTER TABLE authors ADD COLUMN image_ref TEXT;
-- When the providers were asked last (NULL: never), and whether a librarian removed the portrait (no lookups then).
ALTER TABLE authors ADD COLUMN image_checked_at TEXT;
ALTER TABLE authors ADD COLUMN image_locked INTEGER NOT NULL DEFAULT 0;
-- The <uniqueid> entries of author.nfo as a JSON object {"wikidata": "Q46248", ...}; they pin the lookups.
ALTER TABLE authors ADD COLUMN external_ids TEXT;
