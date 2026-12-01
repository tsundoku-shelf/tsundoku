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

CREATE TABLE read_progress (
    book_id     INTEGER PRIMARY KEY REFERENCES books(id) ON DELETE CASCADE,
    locator     TEXT NOT NULL,   -- EPUB CFI or page number
    percent     REAL NOT NULL DEFAULT 0,
    completed   INTEGER NOT NULL DEFAULT 0,
    updated_at  TEXT NOT NULL DEFAULT (datetime('now'))
);
