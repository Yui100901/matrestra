ALTER TABLE engine_runs ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
UPDATE engine_runs SET updated_at=max(started_at,finished_at);
CREATE INDEX engine_runs_recent ON engine_runs(space_id,updated_at DESC,id DESC);
