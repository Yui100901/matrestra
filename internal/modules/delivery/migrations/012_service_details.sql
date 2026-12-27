ALTER TABLE delivery_services ADD COLUMN profile TEXT NOT NULL DEFAULT '{}';
ALTER TABLE delivery_services ADD COLUMN removed INTEGER NOT NULL DEFAULT 0 CHECK (removed IN (0,1));
ALTER TABLE delivery_targets ADD COLUMN removed INTEGER NOT NULL DEFAULT 0 CHECK (removed IN (0,1));
