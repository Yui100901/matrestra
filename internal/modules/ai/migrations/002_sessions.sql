CREATE TABLE ai_sessions (
    space_id TEXT NOT NULL,
    id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    principal_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    lease TEXT NOT NULL,
    deadline INTEGER NOT NULL,
    updated_at INTEGER NOT NULL,
    PRIMARY KEY (space_id, id)
);
CREATE INDEX ai_recent ON ai_sessions(space_id, member_id, principal_id, updated_at DESC, id);
CREATE TABLE ai_turns (
    space_id TEXT NOT NULL,
    id TEXT NOT NULL,
    member_id TEXT NOT NULL,
    session_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    request_id TEXT NOT NULL,
    input_hash TEXT NOT NULL,
    mode TEXT NOT NULL,
    question TEXT NOT NULL,
    state TEXT NOT NULL,
    reply TEXT NOT NULL DEFAULT '',
    attempts TEXT NOT NULL DEFAULT '[]',
    model_revision INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    PRIMARY KEY (space_id,id),
    UNIQUE (space_id,member_id,request_id),
    UNIQUE (space_id,session_id,revision),
    FOREIGN KEY (space_id,session_id) REFERENCES ai_sessions(space_id,id)
);
