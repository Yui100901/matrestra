ALTER TABLE delivery_builds ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
UPDATE delivery_builds SET updated_at=max(started_at,coalesce(json_extract(CAST(result AS TEXT),'$.finishedAt'),0));
CREATE INDEX delivery_builds_recent ON delivery_builds(space_id,updated_at DESC,id DESC);
