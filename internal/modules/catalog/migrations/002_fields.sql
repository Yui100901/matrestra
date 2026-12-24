CREATE TABLE catalog_schemas (
 space_id TEXT PRIMARY KEY, revision INTEGER NOT NULL CHECK(revision>0), fields TEXT NOT NULL
);
CREATE TABLE catalog_profiles (
 space_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0), properties TEXT NOT NULL,
 PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,id) REFERENCES catalog_entries(space_id,id)
);
