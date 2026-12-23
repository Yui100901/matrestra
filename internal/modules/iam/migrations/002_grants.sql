CREATE TABLE roles (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    builtin TEXT,
    name TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('active','disabled','archived')),
    revision INTEGER NOT NULL,
    UNIQUE (space_id,id),
    UNIQUE (space_id,builtin),
    UNIQUE (space_id,name)
);
CREATE TABLE role_versions (
    role_id TEXT NOT NULL REFERENCES roles(id),
    revision INTEGER NOT NULL,
    name TEXT NOT NULL,
    state TEXT NOT NULL,
    actor TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (role_id,revision)
);
CREATE TABLE role_permissions (
    role_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    permission TEXT NOT NULL,
    capability_version INTEGER NOT NULL DEFAULT 1,
    PRIMARY KEY(role_id,revision,permission),
    FOREIGN KEY(role_id,revision) REFERENCES role_versions(role_id,revision)
);
CREATE TABLE role_bindings (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    role_id TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    starts_at INTEGER NOT NULL,
    ends_at INTEGER NOT NULL DEFAULT 0,
    granted_by TEXT NOT NULL,
    revoked_at INTEGER,
    CHECK(ends_at=0 OR ends_at>starts_at),
    FOREIGN KEY(space_id,member_id) REFERENCES memberships(space_id,id),
    FOREIGN KEY(space_id,role_id) REFERENCES roles(space_id,id)
);
CREATE INDEX iam_member_grants ON role_bindings(space_id,member_id,revoked_at);
CREATE INDEX iam_role_grants ON role_bindings(space_id,role_id,revoked_at);
CREATE TABLE binding_scopes (
    binding_id TEXT NOT NULL REFERENCES role_bindings(id),
    project TEXT NOT NULL,
    environment TEXT NOT NULL,
    node TEXT NOT NULL,
    object_id TEXT NOT NULL,
    PRIMARY KEY(binding_id,project,environment,node,object_id)
);
