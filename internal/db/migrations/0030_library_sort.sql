-- The shelf order each user picked: per library (scope is the library id as text) or for the overview page ('all').
CREATE TABLE library_sort (
    user_id     INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    scope       TEXT NOT NULL,   -- 'all' or a library id
    sort        TEXT NOT NULL,   -- title, author, added, read or year
    sort_order  TEXT NOT NULL,   -- asc or desc
    PRIMARY KEY (user_id, scope)
);
