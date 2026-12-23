CREATE TABLE iam_grant_groups (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL,
    name TEXT NOT NULL,
    owner_id TEXT NOT NULL,
    role_id TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    ends_at INTEGER NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    UNIQUE(space_id,name),
    FOREIGN KEY(space_id,owner_id) REFERENCES memberships(space_id,id),
    FOREIGN KEY(space_id,role_id) REFERENCES roles(space_id,id),
    CHECK(ends_at=0 OR ends_at>starts_at)
);

CREATE TABLE iam_group_scopes (
    group_id TEXT NOT NULL REFERENCES iam_grant_groups(id),
    project TEXT NOT NULL,
    environment TEXT NOT NULL,
    node TEXT NOT NULL,
    object_id TEXT NOT NULL,
    PRIMARY KEY(group_id,project,environment,node,object_id)
);

ALTER TABLE role_bindings ADD COLUMN group_id TEXT REFERENCES iam_grant_groups(id);
CREATE UNIQUE INDEX iam_current_group_member ON role_bindings(group_id,member_id)
    WHERE group_id IS NOT NULL AND revoked_at IS NULL;
