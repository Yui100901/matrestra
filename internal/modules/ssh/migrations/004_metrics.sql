CREATE TABLE ssh_metric_policies (
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 revision INTEGER NOT NULL,
 config BLOB NOT NULL,
 actor BLOB NOT NULL,
 job TEXT NOT NULL DEFAULT '',
 next_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY (space_id,node_id)
) STRICT;
CREATE INDEX ssh_metric_due ON ssh_metric_policies(next_at) WHERE next_at>0;
CREATE TABLE ssh_metric_samples (
 seq INTEGER PRIMARY KEY,
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 revision INTEGER NOT NULL,
 sample BLOB NOT NULL
) STRICT;
CREATE INDEX ssh_metric_history ON ssh_metric_samples(space_id,node_id,seq);
CREATE TABLE ssh_metric_events (
 seq INTEGER PRIMARY KEY,
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 closed_at INTEGER NOT NULL DEFAULT 0,
 event BLOB NOT NULL
) STRICT;
CREATE INDEX ssh_metric_history_events ON ssh_metric_events(space_id,node_id,seq);
