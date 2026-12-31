CREATE TABLE ops_diagnostics (
 space_id TEXT NOT NULL, operation_id TEXT NOT NULL, node_id TEXT NOT NULL,
 member TEXT NOT NULL, channel TEXT NOT NULL CHECK(channel IN ('ssh','agent')),
 created_at INTEGER NOT NULL, deadline INTEGER NOT NULL,
 status TEXT NOT NULL, reason TEXT NOT NULL, output TEXT NOT NULL,
 snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id, operation_id, node_id)
);
CREATE UNIQUE INDEX ops_diagnostic_active ON ops_diagnostics(space_id,node_id)
 WHERE status IN ('queued','offered','running');
CREATE INDEX ops_diagnostic_history ON ops_diagnostics(space_id,member,node_id,created_at DESC);
