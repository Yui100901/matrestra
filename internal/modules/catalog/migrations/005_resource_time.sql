-- Older projections have no reliable timestamp. Zero means unknown.
ALTER TABLE catalog_entries ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
