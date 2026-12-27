CREATE TABLE node_server_profiles (
 space_id TEXT NOT NULL,
 node_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0),
 tags BLOB NOT NULL,
 description TEXT NOT NULL,
 PRIMARY KEY(space_id,node_id),
 FOREIGN KEY(space_id,node_id) REFERENCES node_instances(space_id,id)
);
ALTER TABLE node_groups ADD COLUMN servers INTEGER NOT NULL DEFAULT 0 CHECK(servers IN (0,1));
-- Only promote intact all-server groups. Never hide a mixed member from
-- a review or silently turn an arbitrary empty group into a server group.
UPDATE node_groups AS g SET servers=1
 WHERE g.retired=0 AND EXISTS (
 SELECT 1 FROM node_members m WHERE m.space_id=g.space_id AND m.group_id=g.id)
 AND NOT EXISTS (
 SELECT 1 FROM node_members m
 LEFT JOIN node_instances n ON n.space_id=m.space_id AND n.id=m.node_id AND n.retired=0
 LEFT JOIN node_types t ON t.space_id=n.space_id AND t.id=n.type_id
 WHERE m.space_id=g.space_id AND m.group_id=g.id AND coalesce(t.kind,'')<>'server');
