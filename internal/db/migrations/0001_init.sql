-- Initial schema: libraries, series and the books/issues/volumes they contain.

CREATE TABLE libraries (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    root_path   TEXT NOT NULL UNIQUE,
    kind        TEXT NOT NULL CHECK (kind IN ('book', 'manga', 'comic')),
    -- 'managed': Tsundoku renames, sorts and converts files.
    -- 'readonly': files and folders are never touched.
    mode        TEXT NOT NULL DEFAULT 'readonly' CHECK (mode IN ('managed', 'readonly')),
    -- Target format that imported files are converted to, e.g. 'epub' or 'cbz' (managed only).
    target_format TEXT,
    -- Naming template for managed libraries, e.g. '{author}/{series}/{number} - {title}'.
    naming_template TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE authors (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL,
    sort_name   TEXT,
    UNIQUE (name)
);

CREATE TABLE series (
    id          INTEGER PRIMARY KEY,
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    title       TEXT NOT NULL,
    sort_title  TEXT,
    summary     TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_series_library ON series(library_id);

CREATE TABLE books (
    id          INTEGER PRIMARY KEY,
    series_id   INTEGER REFERENCES series(id) ON DELETE SET NULL,
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path        TEXT NOT NULL UNIQUE,
    format      TEXT NOT NULL,   -- epub, pdf, cbz, ...
    title       TEXT NOT NULL,
    number      REAL,            -- volume / issue / chapter number
    page_count  INTEGER,
    size_bytes  INTEGER NOT NULL,
    file_hash   TEXT,
    created_at  TEXT NOT NULL DEFAULT (datetime('now')),
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
CREATE INDEX idx_books_series ON books(series_id);
CREATE INDEX idx_books_library ON books(library_id);

CREATE TABLE book_authors (
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    author_id   INTEGER NOT NULL REFERENCES authors(id) ON DELETE CASCADE,
    role        TEXT NOT NULL DEFAULT 'author', -- author, writer, artist, translator, ...
    PRIMARY KEY (book_id, author_id, role)
);

CREATE TABLE collections (
    id          INTEGER PRIMARY KEY,
    name        TEXT NOT NULL UNIQUE
);

CREATE TABLE collection_series (
    collection_id INTEGER NOT NULL REFERENCES collections(id) ON DELETE CASCADE,
    series_id     INTEGER NOT NULL REFERENCES series(id) ON DELETE CASCADE,
    position      INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY (collection_id, series_id)
);

CREATE VIRTUAL TABLE books_fts USING fts5(title, content='books', content_rowid='id');
CREATE TRIGGER books_ai AFTER INSERT ON books BEGIN
    INSERT INTO books_fts(rowid, title) VALUES (new.id, new.title);
END;
CREATE TRIGGER books_ad AFTER DELETE ON books BEGIN
    INSERT INTO books_fts(books_fts, rowid, title) VALUES ('delete', old.id, old.title);
END;
CREATE TRIGGER books_au AFTER UPDATE ON books BEGIN
    INSERT INTO books_fts(books_fts, rowid, title) VALUES ('delete', old.id, old.title);
    INSERT INTO books_fts(rowid, title) VALUES (new.id, new.title);
END;

-- Users and roles.
--   admin:     everything, incl. users, settings and libraries
--   librarian: edit metadata, approve requests, trigger scans and conversions
--   reader:    read and file requests (which a librarian/admin approves)
CREATE TABLE users (
    id            INTEGER PRIMARY KEY,
    username      TEXT NOT NULL UNIQUE COLLATE NOCASE,
    display_name  TEXT,
    password_hash TEXT NOT NULL,           -- argon2id
    role          TEXT NOT NULL DEFAULT 'reader' CHECK (role IN ('admin', 'librarian', 'reader')),
    -- Requests from this user skip approval.
    auto_approve_requests INTEGER NOT NULL DEFAULT 0,
    -- Optional cap for age ratings (e.g. for children's accounts); NULL = no limit.
    max_age_rating INTEGER,
    created_at    TEXT NOT NULL DEFAULT (datetime('now'))
);

-- Libraries a user may see. Admins see all; others only the listed ones.
CREATE TABLE user_libraries (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    library_id  INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    PRIMARY KEY (user_id, library_id)
);

CREATE TABLE sessions (
    token_hash  TEXT PRIMARY KEY,
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    expires_at  TEXT NOT NULL,
    created_at  TEXT NOT NULL DEFAULT (datetime('now'))
);

CREATE TABLE read_progress (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    book_id     INTEGER NOT NULL REFERENCES books(id) ON DELETE CASCADE,
    locator     TEXT NOT NULL,   -- EPUB CFI or page number
    percent     REAL NOT NULL DEFAULT 0,
    completed   INTEGER NOT NULL DEFAULT 0,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now')),
    PRIMARY KEY (user_id, book_id)
);

-- Per-user reader settings (font, margins, theme, page mode ...), stored as JSON.
CREATE TABLE reader_settings (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    scope       TEXT NOT NULL DEFAULT 'global', -- 'global', 'library:<id>' or 'series:<id>'
    settings    TEXT NOT NULL,
    PRIMARY KEY (user_id, scope)
);
