CREATE TABLE member_notices (
 seq INTEGER PRIMARY KEY,id TEXT NOT NULL UNIQUE,
 space_id TEXT NOT NULL,member_id TEXT NOT NULL,node_id TEXT NOT NULL,
 event_id TEXT NOT NULL,field TEXT NOT NULL,kind TEXT NOT NULL,at INTEGER NOT NULL,read_at INTEGER NOT NULL,
 UNIQUE(space_id,member_id,event_id)
);
CREATE INDEX member_inbox ON member_notices(space_id,member_id,node_id,seq DESC);
