ALTER TABLE ssh_metric_samples ADD COLUMN observed_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ssh_metric_samples ADD COLUMN resources BLOB NOT NULL DEFAULT X'';
UPDATE ssh_metric_samples SET observed_at=json_extract(CAST(sample AS TEXT), '$.at');
CREATE INDEX ssh_metric_time ON ssh_metric_samples(space_id,node_id,observed_at);
