-- Light/dark preference of the web UI, chosen per user: 'system' follows the device,
-- 'light' and 'dark' force a mode. Independent of the theme id.
ALTER TABLE users ADD COLUMN color_mode TEXT NOT NULL DEFAULT 'system';
