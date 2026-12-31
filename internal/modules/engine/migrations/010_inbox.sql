-- Per-graph reverse traversal and previous outcome for the same entry.
-- SQLite can walk the ascending timestamp and its rowid tiebreaker backwards.
CREATE INDEX engine_runs_outcomes ON engine_runs(space_id,graph_id,updated_at)
 WHERE status IN ('failed','partial','timeout','review','success','cancelled');
CREATE INDEX engine_entry_outcomes ON engine_runs(space_id,graph_id,entry,updated_at)
 WHERE status IN ('failed','partial','timeout','review','success');
