CREATE TABLE project_workspaces (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 retired INTEGER NOT NULL DEFAULT 0 CHECK(retired IN(0,1)), PRIMARY KEY(space_id,id)
);
CREATE TABLE project_environments (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 PRIMARY KEY(space_id,project_id,id),
 FOREIGN KEY(space_id,project_id) REFERENCES project_workspaces(space_id,id)
);
CREATE TABLE project_references (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, environment TEXT NOT NULL, id TEXT NOT NULL,
 target TEXT NOT NULL, target_revision INTEGER NOT NULL, capability INTEGER NOT NULL, entry TEXT NOT NULL,
 fields BLOB NOT NULL, groups_digest TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 PRIMARY KEY(space_id,id), UNIQUE(space_id,project_id,environment,target,entry),
 FOREIGN KEY(space_id,project_id,environment) REFERENCES project_environments(space_id,project_id,id)
);
