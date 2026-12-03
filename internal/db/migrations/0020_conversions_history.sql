-- Conversion history (format conversion, stage 3). See docs/conversion.md.
-- The history lists jobs of one library newest first (and per status); the status index alone cannot
-- serve "WHERE library_id = ? ORDER BY id DESC" on a large table.
CREATE INDEX idx_conversions_library ON conversions(library_id, id);
