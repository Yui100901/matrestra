CREATE TABLE node_types (
 space_id TEXT NOT NULL, id TEXT NOT NULL, kind TEXT NOT NULL, name TEXT NOT NULL,
 version INTEGER NOT NULL CHECK(version>0),
 PRIMARY KEY(space_id,id), UNIQUE(space_id,name)
);
CREATE TABLE node_releases (
 space_id TEXT NOT NULL, type_id TEXT NOT NULL, version INTEGER NOT NULL CHECK(version>0),
 name TEXT NOT NULL, definition BLOB NOT NULL, published_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,type_id,version),
 FOREIGN KEY(space_id,type_id) REFERENCES node_types(space_id,id)
);
CREATE TABLE node_instances (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL, type_id TEXT NOT NULL,
 version INTEGER NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 retired INTEGER NOT NULL CHECK(retired IN (0,1)), PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,type_id,version) REFERENCES node_releases(space_id,type_id,version)
);
CREATE INDEX node_by_name ON node_instances(space_id,name,id);
CREATE TABLE node_revisions (
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, revision INTEGER NOT NULL,
 detail BLOB NOT NULL, changed_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,node_id,revision),
 FOREIGN KEY(space_id,node_id) REFERENCES node_instances(space_id,id)
);
CREATE TABLE node_endpoints (
 space_id TEXT NOT NULL, id TEXT NOT NULL, node_id TEXT NOT NULL, detail BLOB NOT NULL,
 PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,node_id) REFERENCES node_instances(space_id,id)
);
CREATE INDEX node_endpoint_owner ON node_endpoints(space_id,node_id);
