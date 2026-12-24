CREATE TABLE delivery_profiles (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,id,revision)
);
CREATE INDEX delivery_project_profiles ON delivery_profiles(space_id,project_id,id,revision);
CREATE TABLE delivery_builds (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, started_at INTEGER NOT NULL,
 status TEXT NOT NULL, result BLOB NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_project_builds ON delivery_builds(space_id,project_id,started_at);
