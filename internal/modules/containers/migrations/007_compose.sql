-- Immutable templates contain field names only. The active release
-- belongs to the physical engine, not to one of its target aliases.
CREATE TABLE containers_manifests (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL,
 manifest BLOB NOT NULL, PRIMARY KEY(space_id,project_id,id)
);
CREATE TABLE containers_stacks (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, engine TEXT NOT NULL,
 name TEXT NOT NULL, target_id TEXT NOT NULL, stage TEXT NOT NULL,
 operation_id TEXT NOT NULL, instances BLOB NOT NULL,
 PRIMARY KEY(space_id,project_id,engine,name)
);
