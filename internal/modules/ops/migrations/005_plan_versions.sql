CREATE TABLE ops_plan_versions (
 space_id TEXT NOT NULL, plan_id TEXT NOT NULL, member TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision > 0), created_at INTEGER NOT NULL,
 definition BLOB NOT NULL,
 PRIMARY KEY(space_id,plan_id,revision),
 FOREIGN KEY(space_id,plan_id) REFERENCES ops_plans(space_id,id)
) STRICT;

-- The last saved revision is known at upgrade. A run may have overridden
-- the saved definition, so never manufacture previous versions from runs.
INSERT INTO ops_plan_versions(space_id,plan_id,member,revision,created_at,definition)
 SELECT space_id,id,member,revision,0,
 CAST(json_extract(CAST(snapshot AS TEXT),'$.Change.definition') AS BLOB)
 FROM ops_plans;
