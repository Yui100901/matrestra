CREATE TABLE containers_operations (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL,
 revision INTEGER NOT NULL, state TEXT NOT NULL, created_at INTEGER NOT NULL,
 applicant TEXT NOT NULL, snapshot BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE INDEX containers_by_project ON containers_operations(space_id,project_id,created_at,id);
CREATE TABLE containers_packages (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, kind TEXT NOT NULL,
 digest TEXT NOT NULL, ciphertext BLOB NOT NULL, PRIMARY KEY(space_id,project_id,id)
);
-- An engine is exclusive across aliases and spaces, including recovery.
CREATE TABLE containers_locks (
 engine TEXT PRIMARY KEY, space_id TEXT NOT NULL, operation TEXT NOT NULL
);
