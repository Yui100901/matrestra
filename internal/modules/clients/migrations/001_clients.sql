CREATE TABLE client_apps(
 id TEXT PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, name TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('public','machine')), redirect_uri TEXT NOT NULL, machine_id TEXT,
 enabled INTEGER NOT NULL CHECK(enabled IN (0,1)), revision INTEGER NOT NULL CHECK(revision>0), created_at INTEGER NOT NULL,
 key_version INTEGER NOT NULL DEFAULT 0, secret_hash BLOB,
 CHECK ((kind='public' AND machine_id IS NULL AND redirect_uri<>'' AND key_version=0 AND secret_hash IS NULL)
     OR (kind='machine' AND machine_id IS NOT NULL AND redirect_uri='')),
 UNIQUE(space_id,machine_id), UNIQUE(space_id,id)
);
CREATE TABLE client_grants(
 id TEXT PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, app_id TEXT NOT NULL,
 member_id TEXT NOT NULL, instance_id TEXT NOT NULL, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL,
 revoked_at INTEGER NOT NULL DEFAULT 0, used INTEGER NOT NULL DEFAULT 0, body BLOB NOT NULL,
 FOREIGN KEY(space_id,app_id) REFERENCES client_apps(space_id,id)
);
CREATE INDEX client_by_app ON client_grants(space_id,app_id,id);
CREATE INDEX client_by_subject ON client_grants(space_id,app_id,member_id,instance_id,revoked_at,expires_at);
