CREATE TABLE delegation_limits (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    permission TEXT NOT NULL,
    capability_version INTEGER NOT NULL,
    project TEXT NOT NULL,
    environment TEXT NOT NULL,
    node TEXT NOT NULL,
    object_id TEXT NOT NULL,
    starts_at INTEGER NOT NULL,
    ends_at INTEGER NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1,
    revoked_at INTEGER,
    issuer TEXT NOT NULL,
    admin_binding TEXT REFERENCES role_bindings(id),
    UNIQUE (admin_binding,permission),
    FOREIGN KEY(space_id,member_id) REFERENCES memberships(space_id,id),
    CHECK(ends_at=0 OR ends_at>starts_at)
);
CREATE INDEX iam_limit_lookup ON delegation_limits(space_id,member_id,permission);

-- Only existing installations need their initial administrators converted.
-- Once consumed, this list must never be repopulated at startup or upgrade.
CREATE TABLE iam_initial_limits (
    binding_id TEXT NOT NULL PRIMARY KEY REFERENCES role_bindings(id)
);
INSERT INTO iam_initial_limits (binding_id)
SELECT b.id FROM role_bindings b JOIN roles r ON b.role_id=r.id
WHERE r.builtin IN ('platform_admin','space_admin') AND b.revoked_at IS NULL;
