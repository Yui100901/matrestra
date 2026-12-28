-- Empty project_id preserves existing, space-wide HTTPS sources and grants.
ALTER TABLE delivery_origins ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
ALTER TABLE delivery_origins ADD COLUMN algorithm TEXT NOT NULL DEFAULT '';
ALTER TABLE delivery_origins ADD COLUMN fingerprint TEXT NOT NULL DEFAULT '';
ALTER TABLE delivery_origins ADD COLUMN address TEXT NOT NULL DEFAULT '';

CREATE TABLE delivery_git_networks (
 space_id TEXT NOT NULL PRIMARY KEY,
 revision INTEGER NOT NULL CHECK(revision>0),
 networks BLOB NOT NULL
);
