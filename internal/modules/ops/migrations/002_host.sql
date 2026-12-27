-- Single-host commands use the same durable run and event records as batches.
-- Legacy runs have neither a request key nor a direct host entry.
ALTER TABLE ops_runs ADD COLUMN host_node TEXT NOT NULL DEFAULT '';
ALTER TABLE ops_runs ADD COLUMN request_key TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX ops_host_request ON ops_runs(space_id,member,request_key) WHERE request_key<>'';
CREATE INDEX ops_host_history ON ops_runs(space_id,member,host_node,started_at DESC,id);
