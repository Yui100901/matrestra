CREATE TABLE ssh_monitor_policies (
 space_id TEXT PRIMARY KEY,
 revision INTEGER NOT NULL CHECK(revision>0),
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)),
 concurrency INTEGER NOT NULL CHECK(concurrency BETWEEN 1 AND 10),
 retention_days INTEGER NOT NULL CHECK(retention_days BETWEEN 0 AND 90),
 cleanup_at INTEGER NOT NULL DEFAULT 0
) STRICT;
CREATE INDEX ssh_metric_age ON ssh_metric_samples(space_id,observed_at);
CREATE INDEX ssh_metric_running ON ssh_bindings(space_id,attempted_at) WHERE collection_status='running';
