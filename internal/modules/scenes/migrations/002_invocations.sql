CREATE TABLE scene_invocations(
 seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, space_id TEXT NOT NULL,
 instance_id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL,
 source TEXT NOT NULL, app_id TEXT NOT NULL, subject TEXT NOT NULL,
 request_key TEXT NOT NULL, digest TEXT NOT NULL,
 state TEXT NOT NULL, due_at INTEGER NOT NULL, body BLOB NOT NULL,
 UNIQUE(space_id,source,app_id,subject,instance_id,name,version,request_key),
 FOREIGN KEY(space_id,instance_id,name,version) REFERENCES scene_operations(space_id,instance_id,name,version)
);
CREATE INDEX scene_history ON scene_invocations(space_id,instance_id,seq);
CREATE INDEX scene_due ON scene_invocations(state,due_at,seq);
CREATE TABLE scene_slots(
 call_id TEXT NOT NULL PRIMARY KEY, invocation TEXT NOT NULL REFERENCES scene_invocations(id),
 space_id TEXT NOT NULL, instance_id TEXT NOT NULL, name TEXT NOT NULL, version INTEGER NOT NULL
);
CREATE INDEX scene_concurrency ON scene_slots(space_id,instance_id,name,version);
CREATE INDEX scene_slot_owner ON scene_slots(invocation);
CREATE TABLE scene_locks(
 space_id TEXT NOT NULL, node_id TEXT NOT NULL, invocation TEXT NOT NULL REFERENCES scene_invocations(id),
 PRIMARY KEY(space_id,node_id)
);
CREATE INDEX scene_lock_owner ON scene_locks(invocation);
