-- Order-insensitive key of author names. "Stephen King", "King, Stephen" and "KING Stephen" are one author; the key
-- (the lower-cased words of the name, sorted) is what finds them. It is NULL until the Go code has filled it in
-- (library.UnifyAuthorOrder at startup and after every scan; SQL cannot case-fold Unicode or sort words).
ALTER TABLE authors ADD COLUMN order_key TEXT;
ALTER TABLE author_aliases ADD COLUMN order_key TEXT;
CREATE INDEX authors_order_key ON authors (order_key);
CREATE INDEX author_aliases_order_key ON author_aliases (order_key);
