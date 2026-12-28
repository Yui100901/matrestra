-- This is a draft relationship only. No listener, trigger or active rule
-- exists until a separate rule operation after both publications.
CREATE TABLE engine_fanout (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL,
 build_id TEXT NOT NULL, deploy_id TEXT NOT NULL, ordinal INTEGER NOT NULL,
 build_digest TEXT NOT NULL, deploy_digest TEXT NOT NULL,
 profile TEXT NOT NULL, route BLOB NOT NULL,
 PRIMARY KEY(space_id,deploy_id),
 UNIQUE(space_id,project_id,build_id,ordinal),
 CHECK (build_id<>deploy_id),
 FOREIGN KEY(space_id,build_id) REFERENCES engine_graphs(space_id,id),
 FOREIGN KEY(space_id,deploy_id) REFERENCES engine_graphs(space_id,id)
);
-- The template also checks existing disabled rules before inserting one.
CREATE INDEX engine_fanout_rules ON engine_rules(space_id,graph_id,version,upstream,upstream_version)
 WHERE source='UPSTREAM';
