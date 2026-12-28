CREATE TABLE ai_model_catalog (
    space_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL CHECK (revision > 0),
    endpoints TEXT NOT NULL,
    changed_by TEXT NOT NULL,
    changed_at INTEGER NOT NULL
);
