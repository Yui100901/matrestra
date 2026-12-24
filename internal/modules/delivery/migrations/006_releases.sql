CREATE TABLE delivery_releases (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL,
 state TEXT NOT NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL,
 applicant TEXT NOT NULL, artifact_id TEXT NOT NULL, snapshot BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_releases_by_project ON delivery_releases(space_id,project_id,created_at,id);
CREATE TABLE delivery_decisions (
 space_id TEXT NOT NULL, release_id TEXT NOT NULL, id TEXT NOT NULL, actor TEXT NOT NULL,
 at INTEGER NOT NULL, decision TEXT NOT NULL, detail TEXT NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,release_id)
);
CREATE TABLE delivery_release_log (
 space_id TEXT NOT NULL, release_id TEXT NOT NULL, id TEXT NOT NULL, actor TEXT NOT NULL,
 at INTEGER NOT NULL, action TEXT NOT NULL, detail TEXT NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_release_events ON delivery_release_log(space_id,release_id,at);
CREATE TABLE delivery_verified (
 physical TEXT NOT NULL, space_id TEXT NOT NULL, project_id TEXT NOT NULL, release_id TEXT NOT NULL,
 slot TEXT NOT NULL, artifact_id TEXT NOT NULL, digest TEXT NOT NULL,
 PRIMARY KEY(physical,slot)
);
CREATE INDEX delivery_prior_content ON delivery_verified(physical,digest);
