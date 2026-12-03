-- How the author is written in file and folder names of a managed book library: "natural" (J. R. R.
-- Tolkien) or "sorted" (Tolkien, J. R. R.). Applies to the standard scheme and to {author} in custom
-- templates; {author_sort} is always sorted. Ignored for manga and comic libraries.
ALTER TABLE libraries ADD COLUMN naming_author TEXT NOT NULL DEFAULT 'natural' CHECK (naming_author IN ('natural', 'sorted'));
