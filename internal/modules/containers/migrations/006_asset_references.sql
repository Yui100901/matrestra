-- Keep the complete reference set query independent of the history page.
CREATE INDEX containers_by_engine_state ON containers_operations(
 space_id, json_extract(CAST(snapshot AS TEXT),'$.host.engine'), state
) WHERE state IN ('success','queued','running','inspecting','review')
 AND json_extract(CAST(snapshot AS TEXT),'$.kind') IN ('capture','restore','recreate','recover');
