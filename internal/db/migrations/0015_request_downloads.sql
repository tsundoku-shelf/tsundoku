-- Requests, stage 3: searching the indexers and following the download. See docs/requests.md.
--
-- The search state: how often a search found nothing, when it ran last and when the worker tries again.
-- The release that was handed to a client, the client and its ID for the download (hash, nzo_id ...).
-- The progress the poller last saw, and, once the download is complete, where its files are on this
-- machine (after the path mapping of the client); stage 4 imports from there.
ALTER TABLE requests ADD COLUMN search_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE requests ADD COLUMN last_search_at TEXT;
ALTER TABLE requests ADD COLUMN next_search_at TEXT;
ALTER TABLE requests ADD COLUMN release_title TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN release_indexer TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN release_protocol TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN release_size INTEGER NOT NULL DEFAULT 0;
ALTER TABLE requests ADD COLUMN client_id INTEGER REFERENCES download_clients(id) ON DELETE SET NULL;
ALTER TABLE requests ADD COLUMN client_item_id TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN grabbed_at TEXT;
ALTER TABLE requests ADD COLUMN download_state TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN download_progress REAL NOT NULL DEFAULT 0;   -- 0 to 1
ALTER TABLE requests ADD COLUMN download_speed INTEGER NOT NULL DEFAULT 0;    -- bytes per second
ALTER TABLE requests ADD COLUMN download_eta INTEGER NOT NULL DEFAULT -1;     -- seconds; -1 unknown
ALTER TABLE requests ADD COLUMN download_path TEXT NOT NULL DEFAULT '';
CREATE INDEX idx_requests_next_search ON requests(status, next_search_at);
