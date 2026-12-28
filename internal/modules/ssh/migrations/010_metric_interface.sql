ALTER TABLE ssh_bindings ADD COLUMN metric_interface TEXT NOT NULL DEFAULT '';
ALTER TABLE ssh_bindings ADD COLUMN metric_interface_revision INTEGER NOT NULL DEFAULT 0;
