CREATE TABLE ssh_bindings (
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 binding BLOB NOT NULL, PRIMARY KEY(space_id,node_id)
);
CREATE TABLE ssh_verifications (
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, revision INTEGER NOT NULL,
 record BLOB NOT NULL, PRIMARY KEY(space_id,node_id,revision),
 FOREIGN KEY(space_id,node_id) REFERENCES ssh_bindings(space_id,node_id)
);
