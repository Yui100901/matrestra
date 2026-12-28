CREATE TABLE delivery_execution_settings (
 space_id TEXT NOT NULL,
 project_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision > 0),
 parallel INTEGER NOT NULL CHECK (parallel BETWEEN 0 AND 100),
 workspace_root TEXT NOT NULL,
 timeout_seconds INTEGER NOT NULL CHECK (timeout_seconds BETWEEN 0 AND 1800),
 PRIMARY KEY(space_id, project_id)
);
