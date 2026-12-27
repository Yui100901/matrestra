-- Optional organizational link only. Graph authorization remains independent.
ALTER TABLE engine_graphs ADD COLUMN project_id TEXT NOT NULL DEFAULT '';
