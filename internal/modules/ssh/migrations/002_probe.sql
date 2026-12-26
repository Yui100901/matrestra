-- Only retain the outcome of an explicit probe of this binding revision.
ALTER TABLE ssh_bindings ADD COLUMN probe_status TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_bindings ADD COLUMN probed_at INTEGER NOT NULL DEFAULT 0;
