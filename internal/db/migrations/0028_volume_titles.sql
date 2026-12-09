-- Titles of the known volumes, so the missing ones can be told apart by name and not only by number.

-- The title a provider gives the volume, cleaned of "Vol. 3" and the series name; empty if it has none
-- worth showing. Filled when a metadata job reads the series from its providers.
ALTER TABLE series_known_volumes ADD COLUMN title TEXT NOT NULL DEFAULT '';
