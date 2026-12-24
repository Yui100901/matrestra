CREATE TABLE ai_tool_policies (
    space_id TEXT NOT NULL,
    tool TEXT NOT NULL CHECK (tool='graph.save_draft'),
    member_id TEXT NOT NULL,
    member_revision INTEGER NOT NULL,
    graph_id TEXT NOT NULL,
    revision INTEGER NOT NULL CHECK (revision>0),
    enabled INTEGER NOT NULL CHECK (enabled IN (0,1)),
    generation INTEGER NOT NULL,
    specification TEXT NOT NULL,
    updated_by TEXT NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY(space_id,tool,member_id,graph_id)
);
