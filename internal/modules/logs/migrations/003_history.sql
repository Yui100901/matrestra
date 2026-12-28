CREATE TABLE log_history (
 space_id TEXT NOT NULL, source_id TEXT NOT NULL, revision INTEGER NOT NULL,
 sequence INTEGER NOT NULL CHECK(sequence>0), event_at INTEGER NOT NULL,
 expires_at INTEGER NOT NULL, sealed BLOB NOT NULL,
 PRIMARY KEY(space_id,source_id,revision,sequence)
);
CREATE INDEX log_history_expiry ON log_history(expires_at);
CREATE INDEX log_history_time ON log_history(space_id,source_id,revision,event_at,sequence);

CREATE TABLE log_positions (
 space_id TEXT NOT NULL, source_id TEXT NOT NULL, revision INTEGER NOT NULL,
 sequence INTEGER NOT NULL CHECK(sequence>=0), sealed BLOB NOT NULL,
 PRIMARY KEY(space_id,source_id)
);
