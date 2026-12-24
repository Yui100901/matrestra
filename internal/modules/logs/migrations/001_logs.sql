CREATE TABLE log_sources (
 space_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 kind TEXT NOT NULL, target TEXT NOT NULL, selector TEXT NOT NULL,
 source BLOB NOT NULL, actor BLOB NOT NULL, identity TEXT NOT NULL,
 PRIMARY KEY(space_id,id), UNIQUE(space_id,kind,target,selector)
);
