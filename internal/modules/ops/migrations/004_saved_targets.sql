CREATE TABLE ops_saved_targets (
 space_id TEXT NOT NULL,
 member TEXT NOT NULL,
 id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK (revision > 0),
 rule BLOB NOT NULL,
 PRIMARY KEY(space_id,member,id)
) STRICT;
