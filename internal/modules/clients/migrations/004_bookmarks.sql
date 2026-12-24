-- Public IDs do not expose the global sequence or traffic in other rooms.
CREATE TABLE client_bookmarks(
 id TEXT PRIMARY KEY NOT NULL,
 grant_id TEXT NOT NULL REFERENCES client_grants(id),
 position INTEGER NOT NULL CHECK(position>=0),
 expires_at INTEGER NOT NULL,
 UNIQUE(grant_id,position)
);
CREATE INDEX client_bookmarks_expiry ON client_bookmarks(expires_at);
