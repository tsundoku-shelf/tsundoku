-- Where the motif of the series picture is (fractions 0..1 from the top left) and the picture's width / height, so the
-- shelf can cut the slices across the spines around it. banner_focus_version is the banner_version they were worked out
-- for; a different one (new picture) makes the server compute them again. NULL x/y with a version: no focus found.
ALTER TABLE series ADD COLUMN banner_focus_x REAL;
ALTER TABLE series ADD COLUMN banner_focus_y REAL;
ALTER TABLE series ADD COLUMN banner_aspect REAL;
ALTER TABLE series ADD COLUMN banner_focus_version INTEGER NOT NULL DEFAULT 0;
