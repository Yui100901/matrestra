CREATE TABLE device_challenges (
 device_id TEXT PRIMARY KEY NOT NULL REFERENCES device_identities(id),
 generation INTEGER NOT NULL, digest BLOB NOT NULL CHECK(length(digest)=32),
 expires_at INTEGER NOT NULL
);
