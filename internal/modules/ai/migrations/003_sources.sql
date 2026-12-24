CREATE TABLE ai_sources (
    space_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    refs TEXT NOT NULL,
    revision TEXT NOT NULL,
    PRIMARY KEY(space_id,turn_id),
    FOREIGN KEY(space_id,turn_id) REFERENCES ai_turns(space_id,id)
);
