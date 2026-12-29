-- NULL marks work accepted before resource-aware admission. An empty string
-- explicitly opts out. The current lease is the only ownership record.
ALTER TABLE jobs ADD COLUMN resource_keys TEXT;
