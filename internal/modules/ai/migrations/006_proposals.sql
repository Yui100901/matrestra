CREATE TABLE ai_proposals (
    space_id TEXT NOT NULL,
    id TEXT NOT NULL,
    tool TEXT NOT NULL CHECK(tool='graph.save_draft'),
    tool_spec TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    actor TEXT NOT NULL,
    graph_id TEXT NOT NULL,
    graph_revision INTEGER NOT NULL,
    graph_name TEXT NOT NULL,
    latest INTEGER NOT NULL,
    policy_revision INTEGER NOT NULL,
    actor_session TEXT NOT NULL,
    snapshot TEXT NOT NULL,
    reviewer TEXT NOT NULL DEFAULT '',
    approval TEXT NOT NULL DEFAULT '',
    revision INTEGER NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('pending','approved','rejected','revoked','expired','claimed','saved','unknown')),
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    PRIMARY KEY(space_id,id),
    UNIQUE(space_id,turn_id),
    FOREIGN KEY(space_id,turn_id) REFERENCES ai_suggestions(space_id,turn_id)
);
CREATE INDEX ai_proposal_revision ON ai_proposals(space_id,graph_id,graph_revision);
CREATE INDEX ai_proposal_recent ON ai_proposals(space_id,created_at DESC,id DESC);
CREATE INDEX ai_proposal_owner ON ai_proposals(space_id,member_id,created_at DESC);
CREATE INDEX ai_proposal_policy ON ai_proposals(space_id,tool,member_id,graph_id,state);

CREATE TABLE ai_tool_receipts (
    space_id TEXT NOT NULL,
    operation_id TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('committed','unknown')),
    graph_id TEXT NOT NULL,
    graph_revision INTEGER NOT NULL,
    recorded_at INTEGER NOT NULL,
    PRIMARY KEY(space_id,operation_id),
    FOREIGN KEY(space_id,operation_id) REFERENCES ai_proposals(space_id,id)
);
