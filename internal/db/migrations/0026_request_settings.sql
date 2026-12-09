-- Instance-wide options of the request feature: key and value as text. Known keys:
-- preferred_protocol ('usenet' | 'torrent' | 'none', default usenet). See docs/requests.md.
CREATE TABLE request_settings (
    key   TEXT PRIMARY KEY,
    value TEXT NOT NULL
);
