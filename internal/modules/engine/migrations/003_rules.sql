CREATE TABLE engine_rules (
 space_id TEXT NOT NULL, id TEXT NOT NULL, graph_id TEXT NOT NULL, version INTEGER NOT NULL,
 revision INTEGER NOT NULL, source TEXT NOT NULL, upstream TEXT NOT NULL, upstream_version INTEGER NOT NULL,
 spec BLOB NOT NULL, enabled INTEGER NOT NULL, actor BLOB NOT NULL, next_at INTEGER NOT NULL,
 last_at INTEGER NOT NULL, enabled_at INTEGER NOT NULL, PRIMARY KEY(space_id,id),
 FOREIGN KEY(space_id,graph_id,version) REFERENCES engine_versions(space_id,graph_id,version)
);
CREATE INDEX engine_wake ON engine_rules(next_at) WHERE enabled=1 AND next_at>0;
CREATE INDEX engine_upstream ON engine_rules(space_id,upstream,upstream_version) WHERE enabled=1;
CREATE TABLE engine_triggers (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, graph_id TEXT NOT NULL, entry TEXT NOT NULL,
 rule_id TEXT NOT NULL, revision INTEGER NOT NULL, source TEXT NOT NULL, actor TEXT NOT NULL,
 at INTEGER NOT NULL, reason TEXT NOT NULL, run_id TEXT NOT NULL, event_key TEXT NOT NULL
);
CREATE INDEX engine_trigger_history ON engine_triggers(space_id,graph_id,seq DESC);
CREATE INDEX engine_trigger_run ON engine_triggers(space_id,run_id);
CREATE UNIQUE INDEX engine_trigger_once ON engine_triggers(space_id,rule_id,event_key) WHERE reason='started' AND rule_id<>'';
CREATE TABLE engine_dispatch (
 space_id TEXT NOT NULL, job TEXT NOT NULL, rule_id TEXT NOT NULL, revision INTEGER NOT NULL, PRIMARY KEY(space_id,job),
 FOREIGN KEY(space_id,rule_id) REFERENCES engine_rules(space_id,id)
);
