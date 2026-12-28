CREATE TABLE ssh_inspections (
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 state BLOB NOT NULL,
 PRIMARY KEY(space_id,node_id)
) STRICT;
