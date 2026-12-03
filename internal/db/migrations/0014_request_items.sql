-- Requests, stage 2: what users ask for. See docs/requests.md.
--
-- status:
--   pending      waits for a librarian or admin to approve it
--   approved     queued for the search (stage 3 picks these up)
--   searching    a release is being looked for
--   downloading  a download client works on it
--   importing    the finished download is being imported
--   available    in the library
--   failed       nothing found or the download failed; status_detail says why
--   denied       a librarian or admin said no; status_detail may hold the reason
--   cancelled    withdrawn by the requester or by a librarian or admin
CREATE TABLE requests (
    id            INTEGER PRIMARY KEY,
    user_id       INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    media_type    TEXT NOT NULL CHECK (media_type IN ('book', 'manga', 'comic')),
    title         TEXT NOT NULL,
    author        TEXT NOT NULL DEFAULT '',      -- author, or series name for a single volume
    volume        REAL,                          -- volume or issue number; NULL for a whole book or series
    year          INTEGER,
    isbn          TEXT,                          -- normalized ISBN-13
    provider      TEXT NOT NULL DEFAULT '',      -- metadata provider of the hit this request came from
    provider_id   TEXT NOT NULL DEFAULT '',
    cover_url     TEXT NOT NULL DEFAULT '',      -- the provider's address; shown through a proxy
    description   TEXT NOT NULL DEFAULT '',
    language      TEXT NOT NULL DEFAULT '',
    -- A request for missing volumes of a series that is already in the library.
    series_id     INTEGER REFERENCES series(id) ON DELETE SET NULL,
    status        TEXT NOT NULL DEFAULT 'pending' CHECK (status IN
                    ('pending', 'approved', 'searching', 'downloading', 'importing', 'available', 'failed', 'denied', 'cancelled')),
    status_detail TEXT NOT NULL DEFAULT '',
    decided_by    INTEGER REFERENCES users(id) ON DELETE SET NULL,
    decided_at    TEXT,
    created_at    TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at    TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_requests_user ON requests(user_id, status);
CREATE INDEX idx_requests_status ON requests(status, id);
