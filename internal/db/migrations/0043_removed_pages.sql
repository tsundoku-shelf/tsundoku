-- Pages a cover cleanup removed (JSON array of ints, see media.Prepared.Removed), so that restoring the
-- original can move reading positions and marks back.
ALTER TABLE conversions ADD COLUMN removed_pages TEXT NOT NULL DEFAULT '';
