-- A personal saved rule keeps only the last accepted member IDs. Never
-- retain names, addresses, outputs or credentials in this comparison.
ALTER TABLE ops_saved_targets ADD COLUMN confirmed BLOB;
ALTER TABLE ops_saved_targets ADD COLUMN confirmed_at INTEGER NOT NULL DEFAULT 0;
