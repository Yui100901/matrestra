CREATE TABLE containers_hosts (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, fingerprint TEXT NOT NULL,
 engine TEXT NOT NULL, platform TEXT NOT NULL,
 PRIMARY KEY(fingerprint), UNIQUE(engine)
);
