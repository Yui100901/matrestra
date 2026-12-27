-- One bounded snapshot for the currently pinned binding only. The attempt
-- ID protects an in-flight collection against a late response or a rebind.
ALTER TABLE ssh_bindings ADD COLUMN collection_id TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_bindings ADD COLUMN collection_status TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_bindings ADD COLUMN attempted_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ssh_bindings ADD COLUMN sampled_at INTEGER NOT NULL DEFAULT 0;
ALTER TABLE ssh_bindings ADD COLUMN sample BLOB;
