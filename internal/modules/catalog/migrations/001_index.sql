CREATE TABLE catalog_entries (
 space_id TEXT NOT NULL, id TEXT NOT NULL, owner TEXT NOT NULL, kind TEXT NOT NULL,
 name TEXT NOT NULL, project TEXT NOT NULL, environment TEXT NOT NULL, node TEXT NOT NULL, object_id TEXT NOT NULL,
 revision INTEGER NOT NULL CHECK(revision>0), retired INTEGER NOT NULL CHECK(retired IN (0,1)),
 PRIMARY KEY(space_id,id)
);
CREATE INDEX catalog_order ON catalog_entries(space_id, name, id);
CREATE TABLE catalog_links (
 space_id TEXT NOT NULL, id TEXT NOT NULL, owner TEXT NOT NULL, kind TEXT NOT NULL,
 target TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 PRIMARY KEY(space_id,owner,kind,id,target),
 FOREIGN KEY(space_id,target) REFERENCES catalog_entries(space_id,id)
);
CREATE INDEX catalog_incoming ON catalog_links(space_id,target);
