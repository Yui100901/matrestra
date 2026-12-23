CREATE TABLE platform_instance (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    instance_id TEXT NOT NULL UNIQUE,
    key_check TEXT NOT NULL,
    frozen INTEGER NOT NULL CHECK (frozen IN (0,1))
);

CREATE TABLE platform_migrations (
    module TEXT NOT NULL,
    version INTEGER NOT NULL CHECK (version > 0),
    dependencies TEXT NOT NULL,
    checksum TEXT NOT NULL,
    applied_at INTEGER NOT NULL,
    PRIMARY KEY (module, version)
);
