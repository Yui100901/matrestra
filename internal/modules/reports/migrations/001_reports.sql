CREATE TABLE sample_reports (
 space_id TEXT NOT NULL,
 id TEXT NOT NULL,
 status TEXT NOT NULL DEFAULT 'accepted',
 PRIMARY KEY (space_id,id)
);
