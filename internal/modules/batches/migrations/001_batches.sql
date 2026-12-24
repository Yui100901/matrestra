CREATE TABLE batch_previews(
 id TEXT PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, member_id TEXT NOT NULL, expires_at INTEGER NOT NULL, plan BLOB NOT NULL
);
CREATE INDEX batch_expiry ON batch_previews(expires_at);
CREATE TABLE batch_runs(
 seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, space_id TEXT NOT NULL, group_id TEXT NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('running','draining','paused','stopping','finished')),
 due_at INTEGER NOT NULL, header BLOB NOT NULL
);
CREATE INDEX batch_history ON batch_runs(space_id,group_id,seq);
CREATE INDEX batch_work ON batch_runs(due_at,id) WHERE state IN ('running','draining','stopping');
CREATE TABLE batch_targets(
 operation_id TEXT PRIMARY KEY NOT NULL, run_id TEXT NOT NULL REFERENCES batch_runs(id),
 node_id TEXT NOT NULL, kind TEXT NOT NULL, planned INTEGER NOT NULL CHECK(planned IN (0,1)),
 position INTEGER NOT NULL, detail BLOB NOT NULL,
 UNIQUE(run_id,node_id), UNIQUE(run_id,position)
);
CREATE TABLE batch_retries(
 prior_id TEXT PRIMARY KEY NOT NULL REFERENCES batch_targets(operation_id),
 next_id TEXT NOT NULL UNIQUE REFERENCES batch_targets(operation_id),
 run_id TEXT NOT NULL REFERENCES batch_runs(id)
);
