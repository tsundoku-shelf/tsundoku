-- Requests, stage 1: connections to Prowlarr and to download clients. See docs/requests.md.
-- Secrets (API keys, passwords) are sealed with the key in the data folder (internal/secrets), with
-- the row and column as context; they never leave the server in clear text.

-- The indexer manager. One row today (Prowlarr); the table allows more later.
CREATE TABLE indexers (
    id         INTEGER PRIMARY KEY,
    kind       TEXT NOT NULL DEFAULT 'prowlarr' CHECK (kind IN ('prowlarr')),
    name       TEXT NOT NULL,
    base_url   TEXT NOT NULL,
    api_key    BLOB NOT NULL,                  -- sealed
    enabled    INTEGER NOT NULL DEFAULT 1,
    -- Newznab category IDs per media type, comma separated: 7020 ebook, 7030 comics
    cat_book   TEXT NOT NULL DEFAULT '7020',
    cat_manga  TEXT NOT NULL DEFAULT '7030',
    cat_comic  TEXT NOT NULL DEFAULT '7030',
    created_at TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE download_clients (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    kind        TEXT NOT NULL CHECK (kind IN ('qbittorrent', 'transmission', 'deluge', 'sabnzbd', 'nzbget')),
    protocol    TEXT NOT NULL CHECK (protocol IN ('torrent', 'usenet')), -- derived from kind
    base_url    TEXT NOT NULL,
    username    TEXT NOT NULL DEFAULT '',
    password    BLOB,                          -- sealed; not used by SABnzbd
    api_key     BLOB,                          -- sealed; SABnzbd only
    category    TEXT NOT NULL DEFAULT '',      -- category or label for what Tsundoku adds
    enabled     INTEGER NOT NULL DEFAULT 1,
    priority    INTEGER NOT NULL DEFAULT 0,    -- lower is tried first
    -- Path mapping: the client's path of its downloads -> the same folder as Tsundoku sees it
    remote_path TEXT NOT NULL DEFAULT '',
    local_path  TEXT NOT NULL DEFAULT '',
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_download_clients_order ON download_clients(priority, id);
