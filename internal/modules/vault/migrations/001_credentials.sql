CREATE TABLE vault_credentials (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
 purpose TEXT NOT NULL CHECK(purpose IN ('connection','delivery','model','integration')),
 state TEXT NOT NULL CHECK(state IN ('active','paused')),
 version INTEGER NOT NULL CHECK(version>=1), revision INTEGER NOT NULL CHECK(revision>=1),
 PRIMARY KEY(space_id,id), UNIQUE(space_id,name)
);
CREATE TABLE vault_versions (
 space_id TEXT NOT NULL, credential_id TEXT NOT NULL,
 version INTEGER NOT NULL, ciphertext BLOB NOT NULL, created_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,credential_id,version),
 FOREIGN KEY(space_id,credential_id) REFERENCES vault_credentials(space_id,id)
);
CREATE TABLE vault_references (
 space_id TEXT NOT NULL, id TEXT NOT NULL, credential_id TEXT NOT NULL, version INTEGER NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('connection','plan','job')),
 target TEXT NOT NULL, member_id TEXT NOT NULL, member_revision INTEGER NOT NULL, revoked_at INTEGER,
 PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,credential_id,version) REFERENCES vault_versions(space_id,credential_id,version)
);
CREATE INDEX vault_consumer ON vault_references(space_id,member_id,revoked_at);
CREATE UNIQUE INDEX vault_binding ON vault_references(space_id,credential_id,version,kind,target,member_id) WHERE revoked_at IS NULL;
