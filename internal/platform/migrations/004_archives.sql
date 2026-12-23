CREATE TABLE module_archives (
 module TEXT PRIMARY KEY NOT NULL REFERENCES module_states(module),
 record BLOB NOT NULL,
 signature TEXT NOT NULL
);
