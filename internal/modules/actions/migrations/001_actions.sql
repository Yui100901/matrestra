CREATE TABLE action_previews (
 id TEXT PRIMARY KEY NOT NULL, space_id TEXT NOT NULL, member_id TEXT NOT NULL,
 expires_at INTEGER NOT NULL, plan BLOB NOT NULL
);
CREATE INDEX action_expiry ON action_previews(expires_at);
CREATE TABLE action_operations (
 seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, space_id TEXT NOT NULL,
 member_id TEXT NOT NULL, request_id TEXT NOT NULL, source TEXT NOT NULL, parent TEXT NOT NULL,
 accepted_at INTEGER NOT NULL, deadline INTEGER NOT NULL, plan BLOB NOT NULL,
 UNIQUE(space_id,member_id,source,request_id)
);
CREATE INDEX action_parents ON action_operations(space_id,source,parent);
CREATE TABLE action_targets (
 operation_id TEXT PRIMARY KEY NOT NULL REFERENCES action_operations(id),
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, device_id TEXT NOT NULL, generation INTEGER NOT NULL,
 state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', deadline INTEGER NOT NULL,
 attempt TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
 sent_at INTEGER NOT NULL DEFAULT 0, received_at INTEGER NOT NULL DEFAULT 0, finished_at INTEGER NOT NULL DEFAULT 0,
 outputs_json TEXT NOT NULL DEFAULT '', confirm_key TEXT NOT NULL, confirmation TEXT NOT NULL, confirmed_at INTEGER NOT NULL DEFAULT 0,
 after_seq INTEGER NOT NULL DEFAULT 0, reading_id TEXT NOT NULL DEFAULT '', late_outcome TEXT NOT NULL DEFAULT '', late_at INTEGER NOT NULL DEFAULT 0,
 checked_by TEXT NOT NULL DEFAULT '', checked_at INTEGER NOT NULL DEFAULT 0, finding TEXT NOT NULL DEFAULT ''
);
CREATE INDEX action_lookup ON action_targets(space_id,node_id,operation_id);
CREATE INDEX action_timeouts ON action_targets(deadline) WHERE state IN ('queued','sent','received');
CREATE INDEX action_confirm ON action_targets(space_id,node_id,generation) WHERE confirmation='pending';
CREATE TABLE action_dispatch (
 operation_id TEXT PRIMARY KEY NOT NULL REFERENCES action_operations(id),
 space_id TEXT NOT NULL, device_id TEXT NOT NULL, channel TEXT NOT NULL,
 mode TEXT NOT NULL, due_at INTEGER NOT NULL, job_id TEXT NOT NULL DEFAULT ''
);
CREATE INDEX action_poll ON action_dispatch(space_id,device_id,channel,mode,due_at);
CREATE TABLE action_attempts (
 id TEXT PRIMARY KEY NOT NULL, operation_id TEXT NOT NULL REFERENCES action_operations(id),
 number INTEGER NOT NULL, at INTEGER NOT NULL, outcome TEXT NOT NULL,
 UNIQUE(operation_id,number)
);
