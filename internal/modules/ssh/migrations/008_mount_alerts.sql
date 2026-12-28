-- Keep consecutive observations for the currently pinned policy, independent
-- of the smaller display history and of other filesystems on the same host.
ALTER TABLE ssh_metric_policies ADD COLUMN mount_state BLOB NOT NULL DEFAULT X'';
CREATE INDEX ssh_metric_open ON ssh_metric_events(space_id,node_id,seq) WHERE closed_at=0;
