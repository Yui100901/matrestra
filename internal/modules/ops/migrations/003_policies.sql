CREATE TABLE ops_server_policies (
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision > 0),
 policy BLOB NOT NULL,
 PRIMARY KEY(space_id,node_id)
) STRICT;
