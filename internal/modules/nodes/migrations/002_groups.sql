CREATE TABLE node_groups (
 space_id TEXT NOT NULL, id TEXT NOT NULL, name TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), retired INTEGER NOT NULL CHECK(retired IN (0,1)),
 PRIMARY KEY(space_id,id)
);
CREATE TABLE node_members (
 space_id TEXT NOT NULL, group_id TEXT NOT NULL, node_id TEXT NOT NULL, scene_role TEXT NOT NULL,
 PRIMARY KEY(space_id,group_id,node_id),
 FOREIGN KEY(space_id,group_id) REFERENCES node_groups(space_id,id),
 FOREIGN KEY(space_id,node_id) REFERENCES node_instances(space_id,id)
);
CREATE INDEX node_member_refs ON node_members(space_id,node_id);
CREATE TABLE node_snapshots (
 space_id TEXT NOT NULL, id TEXT NOT NULL, group_id TEXT NOT NULL, revision INTEGER NOT NULL,
 frozen BLOB NOT NULL, requester BLOB NOT NULL, created_at INTEGER NOT NULL,
 reviewer BLOB, approved_at INTEGER,
 PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,group_id) REFERENCES node_groups(space_id,id)
);
CREATE INDEX node_snapshot_group ON node_snapshots(space_id,group_id,revision);
