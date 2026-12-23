CREATE TABLE sample_notes (
 space_id TEXT NOT NULL,
 id TEXT NOT NULL,
 received INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY (space_id,id)
);
