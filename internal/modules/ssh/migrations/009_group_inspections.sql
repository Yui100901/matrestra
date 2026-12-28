CREATE TABLE ssh_group_baselines (
 space_id TEXT NOT NULL,
 group_id TEXT NOT NULL,
 version INTEGER NOT NULL,
 membership BLOB NOT NULL,
 baseline BLOB NOT NULL,
 interval_minutes INTEGER NOT NULL,
 next_at INTEGER NOT NULL,
 actor BLOB NOT NULL,
 PRIMARY KEY(space_id,group_id,version)
) STRICT;
CREATE INDEX ssh_group_due ON ssh_group_baselines(next_at) WHERE next_at>0;
CREATE TABLE ssh_group_reports (
 seq INTEGER PRIMARY KEY,
 space_id TEXT NOT NULL,
 group_id TEXT NOT NULL,
 id TEXT NOT NULL,
 membership BLOB NOT NULL,
 report BLOB NOT NULL,
 UNIQUE(space_id,group_id,id)
) STRICT;
CREATE INDEX ssh_group_recent ON ssh_group_reports(space_id,group_id,seq);
