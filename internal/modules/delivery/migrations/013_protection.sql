CREATE TABLE delivery_protection (
    space_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    service TEXT NOT NULL,
    revision INTEGER NOT NULL,
    snapshot BLOB NOT NULL,
    next_at INTEGER NOT NULL,
    cleanup_at INTEGER NOT NULL,
    stale INTEGER NOT NULL DEFAULT 0,
    PRIMARY KEY(space_id,project_id,service)
);
CREATE INDEX delivery_protection_next ON delivery_protection(next_at) WHERE next_at>0;
CREATE INDEX delivery_protection_cleanup ON delivery_protection(cleanup_at) WHERE cleanup_at>0;

CREATE TABLE delivery_protection_copies (
    space_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    service TEXT NOT NULL,
    id TEXT NOT NULL PRIMARY KEY,
    created_at INTEGER NOT NULL,
    snapshot BLOB NOT NULL,
    pinned INTEGER NOT NULL DEFAULT 0 CHECK(pinned IN (0,1)),
    status TEXT NOT NULL CHECK(status IN ('available','deleted','review')),
    verified_at INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX delivery_protection_history ON delivery_protection_copies(space_id,project_id,service,created_at DESC,id DESC);

CREATE TABLE delivery_protection_jobs (
    space_id TEXT NOT NULL,
    project_id TEXT NOT NULL,
    service TEXT NOT NULL,
    id TEXT NOT NULL PRIMARY KEY,
    created_at INTEGER NOT NULL,
    snapshot BLOB NOT NULL,
    status TEXT NOT NULL CHECK(status IN ('queued','running','succeeded','failed','review')),
    finished_at INTEGER NOT NULL DEFAULT 0,
    reason TEXT NOT NULL DEFAULT ''
);
CREATE INDEX delivery_protection_recent ON delivery_protection_jobs(space_id,project_id,service,created_at DESC,id DESC);
CREATE UNIQUE INDEX delivery_protection_active ON delivery_protection_jobs(space_id,project_id,service) WHERE status IN ('queued','running');
