-- The author of a single volume of a series, where it differs from the author of the series (the series
-- "The Meaning of Liff" is by Douglas Adams, its third volume "Afterliff" by John Lloyd and Jon Canter).
-- Names are joined with ", "; empty if no provider told.
ALTER TABLE series_known_volumes ADD COLUMN author TEXT NOT NULL DEFAULT '';
ALTER TABLE series_volume_lookups ADD COLUMN author TEXT NOT NULL DEFAULT '';
