-- Theme id of the web UI, chosen per user. The server does not know the list of themes;
-- the web app falls back to its default for unknown ids.
ALTER TABLE users ADD COLUMN theme TEXT NOT NULL DEFAULT 'papier';
