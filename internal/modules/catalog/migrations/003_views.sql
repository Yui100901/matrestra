CREATE TABLE catalog_views (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), name TEXT NOT NULL COLLATE NOCASE,
 criteria TEXT NOT NULL, PRIMARY KEY(space_id,member_id,id),
 UNIQUE(space_id,member_id,name)
);
