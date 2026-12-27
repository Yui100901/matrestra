CREATE TABLE containers_registries (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, fingerprint TEXT NOT NULL, engine TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision>0), config BLOB NOT NULL,
 PRIMARY KEY (space_id,project_id,fingerprint,engine)
);
