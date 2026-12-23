CREATE TABLE device_last_denials (
 device_id TEXT PRIMARY KEY NOT NULL REFERENCES device_identities(id),
 key_version INTEGER NOT NULL CHECK(key_version>0),
 code TEXT NOT NULL,
 at INTEGER NOT NULL
);
