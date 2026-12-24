CREATE TABLE engine_runs (
 space_id TEXT NOT NULL, id TEXT NOT NULL, graph_id TEXT NOT NULL, version INTEGER NOT NULL,
 entry TEXT NOT NULL, source TEXT NOT NULL, parent TEXT NOT NULL, cause TEXT NOT NULL,
 member TEXT NOT NULL, actor BLOB NOT NULL, request_key TEXT NOT NULL, input_digest TEXT NOT NULL,
 status TEXT NOT NULL, started_at INTEGER NOT NULL, finished_at INTEGER NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,member,source,request_key),
 FOREIGN KEY(space_id,graph_id,version) REFERENCES engine_versions(space_id,graph_id,version)
);
CREATE INDEX engine_history ON engine_runs(space_id,graph_id,started_at);
CREATE TABLE engine_attempts (
 space_id TEXT NOT NULL, run_id TEXT NOT NULL, node TEXT NOT NULL, iteration INTEGER NOT NULL,
 job TEXT NOT NULL, generation INTEGER NOT NULL DEFAULT 0, recovery TEXT NOT NULL,
 status TEXT NOT NULL, input_digest TEXT NOT NULL, started_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(space_id,job,generation), UNIQUE(space_id,run_id,node,iteration,generation),
 FOREIGN KEY(space_id,run_id) REFERENCES engine_runs(space_id,id)
);
CREATE INDEX engine_attempts_run ON engine_attempts(space_id,run_id,status);
