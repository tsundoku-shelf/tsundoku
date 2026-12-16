-- Plain title pages are no longer offered as a second cover. Findings where the pictures differ are
-- checked again by the next duplicate cover check (after the next scan or "check again").
UPDATE books SET duplicate_cover = NULL WHERE duplicate_cover LIKE '%"level":"different"%';
