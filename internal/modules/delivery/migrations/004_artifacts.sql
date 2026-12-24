CREATE TABLE delivery_artifacts (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, build_id TEXT NOT NULL,
 created_at INTEGER NOT NULL, digest TEXT NOT NULL, metadata BLOB NOT NULL, content BLOB NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_project_artifacts ON delivery_artifacts(space_id,project_id,created_at,id);
CREATE TABLE delivery_checks (
 space_id TEXT NOT NULL, artifact_id TEXT NOT NULL, id TEXT NOT NULL, at INTEGER NOT NULL,
 actor TEXT NOT NULL, action TEXT NOT NULL, valid INTEGER NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_recent_checks ON delivery_checks(space_id,artifact_id,at);
CREATE TABLE delivery_holds (
 space_id TEXT NOT NULL, artifact_id TEXT NOT NULL, consumer TEXT NOT NULL,
 PRIMARY KEY(space_id,artifact_id,consumer),
 FOREIGN KEY(space_id,artifact_id) REFERENCES delivery_artifacts(space_id,id)
);
