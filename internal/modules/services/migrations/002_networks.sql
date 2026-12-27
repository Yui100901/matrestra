CREATE TABLE service_networks (
 space_id TEXT PRIMARY KEY NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 networks BLOB NOT NULL
);
