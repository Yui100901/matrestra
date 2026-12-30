-- Older databases only prove membership at the group's current revision.
-- Require a fresh freeze for older plans whose continuity is unknowable.
ALTER TABLE node_members ADD COLUMN placement_revision INTEGER NOT NULL DEFAULT 1 CHECK(placement_revision>0);
UPDATE node_members SET placement_revision=(
 SELECT revision FROM node_groups WHERE space_id=node_members.space_id AND id=node_members.group_id
);
