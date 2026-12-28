CREATE TABLE containers_servers (
 space_id TEXT NOT NULL, server_id TEXT NOT NULL, revision INTEGER NOT NULL,
 enabled INTEGER NOT NULL, engine TEXT NOT NULL, fingerprint TEXT NOT NULL,
 config BLOB NOT NULL,
 PRIMARY KEY(space_id,server_id), UNIQUE(fingerprint), UNIQUE(engine)
);
