CREATE TABLE ai_suggestions (
    space_id TEXT NOT NULL,
    turn_id TEXT NOT NULL,
    report TEXT NOT NULL,
    basis TEXT NOT NULL,
    PRIMARY KEY(space_id,turn_id),
    FOREIGN KEY(space_id,turn_id) REFERENCES ai_turns(space_id,id)
);
