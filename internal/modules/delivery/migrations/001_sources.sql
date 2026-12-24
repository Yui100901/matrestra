CREATE TABLE delivery_sources (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 definition BLOB NOT NULL, sources TEXT NOT NULL,
 PRIMARY KEY(space_id,project_id)
);
CREATE TABLE delivery_locks (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, created_at INTEGER NOT NULL,
 metadata BLOB NOT NULL, context BLOB NOT NULL, content BLOB NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_recent ON delivery_locks(space_id,project_id,created_at);
