CREATE TABLE device_identities (
 id TEXT PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, node_id TEXT NOT NULL,
 type_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 state TEXT NOT NULL CHECK(state IN ('invited','pending','active','revoked','banned','paused')),
 key_version INTEGER NOT NULL CHECK(key_version>0),
 generation INTEGER NOT NULL CHECK(generation>0),
 changed_at INTEGER NOT NULL, reason TEXT NOT NULL,
 UNIQUE(space_id,node_id)
);
CREATE TABLE device_keys (
 device_id TEXT NOT NULL REFERENCES device_identities(id),
 version INTEGER NOT NULL, public_key BLOB NOT NULL UNIQUE CHECK(length(public_key)=32),
 capability INTEGER NOT NULL, created_at INTEGER NOT NULL,
 PRIMARY KEY(device_id,version)
);
CREATE TABLE device_codes (
 id TEXT PRIMARY KEY NOT NULL, device_id TEXT NOT NULL,
 key_version INTEGER NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),
 issuer TEXT NOT NULL, manual INTEGER NOT NULL CHECK(manual IN (0,1)),
 expires_at INTEGER NOT NULL, consumed_at INTEGER,
 UNIQUE(device_id,key_version),
 FOREIGN KEY(device_id,key_version) REFERENCES device_keys(device_id,version)
);
CREATE TABLE device_sessions (
 id TEXT PRIMARY KEY NOT NULL, device_id TEXT NOT NULL, key_version INTEGER NOT NULL,
 generation INTEGER NOT NULL, issued_at INTEGER NOT NULL, last_seen INTEGER NOT NULL, idle_until INTEGER NOT NULL,
 ended_at INTEGER, reason TEXT NOT NULL DEFAULT '',
 FOREIGN KEY(device_id,key_version) REFERENCES device_keys(device_id,version),
 UNIQUE(device_id,generation)
);
CREATE UNIQUE INDEX device_single_session ON device_sessions(device_id) WHERE ended_at IS NULL;
CREATE TABLE device_receipts (
 device_id TEXT NOT NULL REFERENCES device_identities(id), message_id TEXT NOT NULL, expires_at INTEGER NOT NULL,
 PRIMARY KEY(device_id,message_id)
);
CREATE INDEX device_receipt_expiry ON device_receipts(expires_at);
