-- A zero timestamp on an existing workspace means that no modification
-- time was recorded. Do not make all old projects look newly updated.
ALTER TABLE project_workspaces ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE project_workspaces ADD COLUMN updated_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX project_recent ON project_workspaces(space_id,retired,updated_at DESC,id);
CREATE INDEX project_names ON project_workspaces(space_id,retired,name,id);
