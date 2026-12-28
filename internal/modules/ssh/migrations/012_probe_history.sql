-- Keep prior outcomes on the same binding as the latest probe. Existing
-- installations retain their last explicit result without a backfill.
ALTER TABLE ssh_bindings ADD COLUMN probe_previous BLOB;
