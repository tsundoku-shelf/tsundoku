-- Profile pictures. avatar is '' (initials), 'm1'..'m11' (a built-in motif) or 'upload' (an image
-- stored at <data dir>/avatars/<user id>.png). avatar_version changes with every update so the web
-- app can cache the image for a long time and still see a new one at once.
ALTER TABLE users ADD COLUMN avatar TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN avatar_version INTEGER NOT NULL DEFAULT 0;
