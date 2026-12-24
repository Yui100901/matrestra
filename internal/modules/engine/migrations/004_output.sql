CREATE TABLE engine_output(
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, run_id TEXT NOT NULL, at INTEGER NOT NULL, message TEXT NOT NULL,
 FOREIGN KEY(space_id,run_id) REFERENCES engine_runs(space_id,id)
);
CREATE INDEX engine_output_run ON engine_output(space_id,run_id,seq);
