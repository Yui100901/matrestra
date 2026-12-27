-- Keep the immutable history of removed overrides available to existing pins.
ALTER TABLE project_settings ADD COLUMN active INTEGER NOT NULL DEFAULT 1 CHECK (active IN (0,1));
