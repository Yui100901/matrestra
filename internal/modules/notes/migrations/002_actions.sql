CREATE TABLE sample_actions (
    space_id TEXT NOT NULL,
    operation TEXT NOT NULL,
    object_id TEXT NOT NULL,
    permission TEXT NOT NULL,
    PRIMARY KEY (space_id, operation)
);
