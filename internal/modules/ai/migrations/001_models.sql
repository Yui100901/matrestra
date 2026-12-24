CREATE TABLE ai_model_order (
    space_id TEXT PRIMARY KEY,
    revision INTEGER NOT NULL CHECK (revision > 0),
    catalog TEXT NOT NULL,
    aliases TEXT NOT NULL,
    budget_ms INTEGER NOT NULL CHECK (budget_ms BETWEEN 500 AND 25000),
    changed_by TEXT NOT NULL,
    changed_at INTEGER NOT NULL
);
