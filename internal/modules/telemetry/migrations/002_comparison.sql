CREATE INDEX telemetry_samples ON telemetry_records(space_id,node_id,type_id,capability,kind,field,sampled_at DESC,seq DESC);
CREATE INDEX telemetry_compare_current ON telemetry_records(space_id,node_id,type_id,capability,kind,field,sampled_at DESC,seq DESC)
 WHERE disposition='current' OR reason IN ('quality','stale');
