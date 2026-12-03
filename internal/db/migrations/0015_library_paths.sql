-- A library can have several folders. They act as one: series folders with the same relative name in two
-- of them are one series. libraries.root_path stays as the first folder (position 0) for older code paths.
CREATE TABLE library_paths (
    id         INTEGER PRIMARY KEY,
    library_id INTEGER NOT NULL REFERENCES libraries(id) ON DELETE CASCADE,
    path       TEXT NOT NULL UNIQUE,
    position   INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX idx_library_paths_library ON library_paths(library_id, position);

INSERT INTO library_paths (library_id, path, position) SELECT id, root_path, 0 FROM libraries;
