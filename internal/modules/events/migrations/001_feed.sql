CREATE TABLE event_windows (
 space_id TEXT NOT NULL,node_id TEXT NOT NULL,field TEXT NOT NULL,
 revision INTEGER NOT NULL,enabled INTEGER NOT NULL,next_at INTEGER NOT NULL,
 payload BLOB NOT NULL,PRIMARY KEY(space_id,node_id,field)
);
CREATE INDEX event_deadlines ON event_windows(next_at) WHERE enabled=1 AND next_at>0;
CREATE TABLE event_feed (
 seq INTEGER PRIMARY KEY,id TEXT NOT NULL UNIQUE,space_id TEXT NOT NULL,node_id TEXT NOT NULL,
 field TEXT NOT NULL,kind TEXT NOT NULL,record_id TEXT NOT NULL,body BLOB NOT NULL,
 UNIQUE(space_id,node_id,record_id,kind)
);
CREATE INDEX event_node_feed ON event_feed(space_id,node_id,seq DESC);
CREATE TABLE event_subscriptions (
 space_id TEXT NOT NULL,node_id TEXT NOT NULL,field TEXT NOT NULL,member_id TEXT NOT NULL,
 revision INTEGER NOT NULL,enabled INTEGER NOT NULL,after_seq INTEGER NOT NULL,payload BLOB NOT NULL,
 PRIMARY KEY(space_id,member_id,node_id,field)
);
CREATE INDEX event_listeners ON event_subscriptions(space_id,node_id,field,enabled);
CREATE TABLE event_deliveries (
 space_id TEXT NOT NULL,member_id TEXT NOT NULL,event_id TEXT NOT NULL,revision INTEGER NOT NULL,
 PRIMARY KEY(space_id,member_id,event_id), FOREIGN KEY(event_id) REFERENCES event_feed(id)
);
