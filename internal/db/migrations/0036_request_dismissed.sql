-- Clearing finished requests: a request can be hidden from the lists without deleting the row.
-- The series watcher reads the volumes of all requests (also denied and cancelled ones) so it never asks
-- for the same volume twice; deleting rows would make it forget.

-- When the request was removed from the list, NULL while it is shown.
ALTER TABLE requests ADD COLUMN dismissed_at TEXT;
