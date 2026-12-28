-- A preset has no publishable version, schedule, listener or run history.
-- Source membership and grants are still checked when a snapshot is read.
CREATE TABLE engine_presets (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL,
 source_id TEXT NOT NULL, revision INTEGER NOT NULL,
 name TEXT NOT NULL COLLATE NOCASE, description TEXT NOT NULL,
 entries INTEGER NOT NULL, dependencies INTEGER NOT NULL,
 draft BLOB NOT NULL, rules BLOB NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,project_id,name),
 FOREIGN KEY(space_id,source_id) REFERENCES engine_graphs(space_id,id)
);
