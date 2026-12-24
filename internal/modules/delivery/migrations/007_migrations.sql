CREATE TABLE delivery_migrations (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL,
 name TEXT NOT NULL, updated_at INTEGER NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,id,revision)
);
CREATE INDEX delivery_job_inventory ON delivery_migrations(space_id,project_id,updated_at);
-- A rehearsal may fence only its own tested graphs and test service.
CREATE TABLE delivery_handover (
 resource TEXT NOT NULL PRIMARY KEY, space_id TEXT NOT NULL, project_id TEXT NOT NULL,
 migration_id TEXT NOT NULL, graph_id TEXT NOT NULL, version INTEGER NOT NULL,
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1))
);
CREATE INDEX delivery_handover_job ON delivery_handover(space_id,migration_id);
