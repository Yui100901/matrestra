-- For a targeted retry, request_key is the preceding deployment operation.
-- Operators confirming the same failure compete for a single successor.
CREATE UNIQUE INDEX engine_single_retry ON engine_runs(space_id,request_key) WHERE source='DEPLOY_RETRY';
CREATE INDEX engine_batch_runs ON engine_runs(space_id,graph_id,parent,started_at);
