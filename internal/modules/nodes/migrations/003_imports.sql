CREATE TABLE node_import_keys (
 space_id TEXT NOT NULL, external_id TEXT NOT NULL, node_id TEXT NOT NULL,
 PRIMARY KEY(space_id,external_id), UNIQUE(space_id,node_id),
 FOREIGN KEY(space_id,node_id) REFERENCES node_instances(space_id,id)
);
CREATE TABLE node_import_rows (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, batch TEXT NOT NULL, line INTEGER NOT NULL,
 source TEXT NOT NULL, at INTEGER NOT NULL, action TEXT NOT NULL, node_id TEXT NOT NULL, revision INTEGER NOT NULL,
 PRIMARY KEY(space_id,member_id,batch,line),
 FOREIGN KEY(space_id,node_id,revision) REFERENCES node_revisions(space_id,node_id,revision)
);
CREATE INDEX node_import_recent ON node_import_rows(space_id,member_id,at DESC,batch,line);
