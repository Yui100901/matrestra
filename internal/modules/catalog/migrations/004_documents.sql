CREATE TABLE catalog_documents (
 space_id TEXT NOT NULL, resource_id TEXT NOT NULL, id TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0), archived INTEGER NOT NULL CHECK(archived IN (0,1)),
 PRIMARY KEY(space_id,resource_id,id),
 FOREIGN KEY(space_id,resource_id) REFERENCES catalog_entries(space_id,id)
);
CREATE TABLE catalog_versions (
 space_id TEXT NOT NULL, resource_id TEXT NOT NULL, id TEXT NOT NULL, version INTEGER NOT NULL,
 title TEXT NOT NULL, note TEXT NOT NULL, changes TEXT NOT NULL, filename TEXT NOT NULL,
 media TEXT NOT NULL, payload BLOB NOT NULL, member_id TEXT NOT NULL, at INTEGER NOT NULL,
 PRIMARY KEY(space_id,resource_id,id,version),
 FOREIGN KEY(space_id,resource_id,id) REFERENCES catalog_documents(space_id,resource_id,id)
);
CREATE TABLE catalog_pins (
 space_id TEXT NOT NULL, id TEXT NOT NULL, destination TEXT NOT NULL, source TEXT NOT NULL,
 document TEXT NOT NULL, version INTEGER NOT NULL, member_id TEXT NOT NULL, at INTEGER NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,destination,source,document,version),
 FOREIGN KEY(space_id,destination) REFERENCES catalog_entries(space_id,id),
 FOREIGN KEY(space_id,source,document,version) REFERENCES catalog_versions(space_id,resource_id,id,version)
);
CREATE INDEX catalog_pins_source ON catalog_pins(space_id,source,document,version);
