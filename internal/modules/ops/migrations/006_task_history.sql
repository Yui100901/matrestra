-- Resume and reconciliation change the update time independently of start.
CREATE INDEX ops_task_history ON ops_runs(
 space_id, member, COALESCE(NULLIF(json_extract(CAST(snapshot AS TEXT),'$.Summary.updatedAt'),0),started_at) DESC, id DESC
);
