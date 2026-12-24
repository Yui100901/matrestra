ALTER TABLE batch_runs ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
UPDATE batch_runs SET updated_at=max(coalesce(json_extract(CAST(header AS TEXT),'$.Summary.acceptedAt'),0),coalesce(json_extract(CAST(header AS TEXT),'$.Summary.finishedAt'),0));
CREATE INDEX batch_runs_recent ON batch_runs(space_id,updated_at DESC,id DESC);
