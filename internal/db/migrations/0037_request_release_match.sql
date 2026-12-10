-- Release matching: a request made from a series keeps the series name apart from its own title, and a
-- grabbed release is remembered by its indexer GUID and download address, so no second request grabs it.

-- The series name of a request for one volume of a series (empty if it has none). Title is the title of
-- the volume where it was known when the request was made, else the series name as before.
ALTER TABLE requests ADD COLUMN series TEXT NOT NULL DEFAULT '';

-- The GUID the indexer gave the grabbed release, and a hash of the address handed to the client (the
-- address itself carries the API key of the indexer and is not stored).
ALTER TABLE requests ADD COLUMN release_guid TEXT NOT NULL DEFAULT '';
ALTER TABLE requests ADD COLUMN release_addr TEXT NOT NULL DEFAULT '';
