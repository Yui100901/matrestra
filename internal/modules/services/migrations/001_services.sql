CREATE TABLE service_records (
 space_id TEXT NOT NULL, id TEXT NOT NULL, revision INTEGER NOT NULL CHECK(revision>0),
 name TEXT NOT NULL, policy BLOB NOT NULL, actor BLOB NOT NULL, next_at INTEGER NOT NULL,
 boundary INTEGER NOT NULL DEFAULT 0, job TEXT NOT NULL DEFAULT '', generation INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX service_due ON service_records(next_at) WHERE next_at>0;

CREATE TABLE service_observations (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, service_id TEXT NOT NULL, target TEXT NOT NULL,
 at INTEGER NOT NULL, sample BLOB NOT NULL,
 FOREIGN KEY(space_id,service_id) REFERENCES service_records(space_id,id)
);
CREATE INDEX service_recent ON service_observations(space_id,service_id,target,seq DESC);
CREATE TABLE service_incidents (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, service_id TEXT NOT NULL, target TEXT NOT NULL,
 id TEXT NOT NULL, closed_at INTEGER NOT NULL, incident BLOB NOT NULL, UNIQUE(space_id,id),
 FOREIGN KEY(space_id,service_id) REFERENCES service_records(space_id,id)
);
CREATE UNIQUE INDEX service_active ON service_incidents(space_id,service_id,target) WHERE closed_at=0;
CREATE TABLE service_events (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, service_id TEXT NOT NULL, event BLOB NOT NULL,
 FOREIGN KEY(space_id,service_id) REFERENCES service_records(space_id,id)
);
CREATE INDEX service_timeline ON service_events(space_id,service_id,seq DESC);
