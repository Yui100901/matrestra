CREATE TABLE ops_previews (
 id TEXT PRIMARY KEY, space_id TEXT NOT NULL, member TEXT NOT NULL,
 expires_at INTEGER NOT NULL, snapshot BLOB NOT NULL
);
CREATE INDEX ops_expiry ON ops_previews(expires_at);
CREATE TABLE ops_plans (
 space_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL, member TEXT NOT NULL,
 next_at INTEGER NOT NULL, snapshot BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE INDEX ops_due ON ops_plans(next_at) WHERE next_at>0;
CREATE TABLE ops_runs (
 space_id TEXT NOT NULL, id TEXT NOT NULL, member TEXT NOT NULL, plan_id TEXT NOT NULL,
 due INTEGER NOT NULL, status TEXT NOT NULL, started_at INTEGER NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX ops_history ON ops_runs(space_id,member,started_at);
CREATE UNIQUE INDEX ops_occurrence ON ops_runs(space_id,plan_id,due) WHERE due>0;
CREATE TABLE ops_events (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, run_id TEXT NOT NULL, node_id TEXT NOT NULL, at INTEGER NOT NULL, result BLOB NOT NULL,
 FOREIGN KEY(space_id,run_id) REFERENCES ops_runs(space_id,id)
);
CREATE INDEX ops_node_logs ON ops_events(space_id,node_id,seq);
CREATE INDEX ops_run_logs ON ops_events(space_id,run_id,seq);
CREATE TABLE ops_ticks (
 space_id TEXT NOT NULL, plan_id TEXT NOT NULL, member TEXT NOT NULL, name TEXT NOT NULL,
 due INTEGER NOT NULL, at INTEGER NOT NULL, status TEXT NOT NULL, run_id TEXT NOT NULL,
 PRIMARY KEY(space_id,plan_id,due)
);
