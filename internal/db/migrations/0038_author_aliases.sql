-- Other spellings of an author. A librarian can rename an author and merge duplicates ("FURUDATE Haruichi" and
-- "Haruichi Furudate"). The old names must keep leading to the surviving author: files and metadata providers still
-- carry them, and every rescan would otherwise create the duplicate again. Whatever looks an author up by name
-- (scanner, metadata edits and refreshes, author.nfo) asks this table first.
--
-- The name is compared case-insensitively (NOCASE folds ASCII), so "FURUDATE Haruichi" and "Furudate Haruichi" are
-- one alias. Deleting the author deletes its aliases.
--
-- No extra flag marks edited authors: the cleanup of authors without works skips every author that has an alias,
-- which is exactly the set of authors a user renamed or merged. A merged author whose files are gone for a while
-- therefore keeps its spellings; it stays hidden because the author views only list authors with works.
CREATE TABLE author_aliases (
    name      TEXT NOT NULL PRIMARY KEY COLLATE NOCASE,
    author_id INTEGER NOT NULL REFERENCES authors(id) ON DELETE CASCADE
);
CREATE INDEX author_aliases_author ON author_aliases (author_id);
