-- A manual round is rooted at its first run. Keep the run as the sole
-- source of execution state, with at most one receipt per segment.
CREATE TABLE ops_group_runs (
 space_id TEXT NOT NULL, member TEXT NOT NULL, round_id TEXT NOT NULL,
 segment INTEGER NOT NULL, run_id TEXT NOT NULL,
 PRIMARY KEY(space_id,member,round_id,segment),
 UNIQUE(space_id,run_id),
 FOREIGN KEY(space_id,run_id) REFERENCES ops_runs(space_id,id) ON DELETE CASCADE
);
