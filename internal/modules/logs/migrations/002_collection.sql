-- Only timestamps and closed status values are durable. Content, raw errors,
-- viewer identities, filters and provider cursors must stay out of this record.
ALTER TABLE log_sources ADD COLUMN attempted_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE log_sources ADD COLUMN collected_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE log_sources ADD COLUMN collection_state TEXT NOT NULL DEFAULT '' CHECK(collection_state IN ('','ok','offline','failed'));
