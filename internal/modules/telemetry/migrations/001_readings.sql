CREATE TABLE telemetry_records (
 seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE,
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, type_id TEXT NOT NULL, capability INTEGER NOT NULL,
 device_id TEXT NOT NULL, observation_id TEXT NOT NULL, digest BLOB NOT NULL,
 generation INTEGER NOT NULL, sequence INTEGER NOT NULL, kind TEXT NOT NULL, field TEXT NOT NULL,
 sampled_at INTEGER NOT NULL, received_at INTEGER NOT NULL, fresh_until INTEGER NOT NULL,
 quality TEXT NOT NULL, disposition TEXT NOT NULL, reason TEXT NOT NULL, value_json TEXT NOT NULL,
 UNIQUE(space_id,device_id,observation_id)
);
CREATE INDEX telemetry_latest ON telemetry_records(space_id,node_id,type_id,capability,kind,field,seq DESC) WHERE disposition<>'history';
CREATE INDEX telemetry_recent ON telemetry_records(space_id,node_id,kind,seq DESC);
CREATE INDEX telemetry_series ON telemetry_records(space_id,node_id,kind,field,seq DESC);

CREATE TABLE telemetry_desired (
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, type_id TEXT NOT NULL, capability INTEGER NOT NULL,
 field TEXT NOT NULL, revision INTEGER NOT NULL, value_json TEXT NOT NULL,
 requested_at INTEGER NOT NULL, member_id TEXT NOT NULL, cause TEXT NOT NULL, after_seq INTEGER NOT NULL,
 PRIMARY KEY(space_id,node_id,type_id,capability,field)
);
