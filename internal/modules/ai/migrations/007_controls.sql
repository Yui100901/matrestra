CREATE TABLE ai_control_policies (
    space_id TEXT NOT NULL, tool TEXT NOT NULL, member_id TEXT NOT NULL,
    target TEXT NOT NULL, option TEXT NOT NULL, revision INTEGER NOT NULL,
    enabled INTEGER NOT NULL, snapshot BLOB NOT NULL,
    PRIMARY KEY(space_id,tool,member_id,target,option)
);
CREATE INDEX ai_control_member ON ai_control_policies(space_id,member_id,enabled);

-- The admission ID and last reconciled result are part of the same
-- transaction as the formal business command. No external call is made here.
CREATE TABLE ai_controls (
    seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, space_id TEXT NOT NULL,
    tool TEXT NOT NULL, member_id TEXT NOT NULL, target TEXT NOT NULL, option TEXT NOT NULL,
    request_key TEXT NOT NULL, revision INTEGER NOT NULL, state TEXT NOT NULL,
    expires_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, snapshot BLOB NOT NULL,
    run_id TEXT NOT NULL DEFAULT '', result TEXT NOT NULL DEFAULT 'not_sent',
    UNIQUE(space_id,member_id,request_key)
);
CREATE INDEX ai_control_history ON ai_controls(space_id,seq DESC);
CREATE INDEX ai_control_owner ON ai_controls(space_id,member_id,seq DESC);
CREATE INDEX ai_control_policy ON ai_controls(space_id,tool,member_id,target,option,state);
