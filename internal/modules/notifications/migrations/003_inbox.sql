-- Source records and access decisions remain in their owning modules.
CREATE TABLE notification_subscriptions (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, revision INTEGER NOT NULL,
 minimum TEXT NOT NULL, connection INTEGER NOT NULL, mounts INTEGER NOT NULL, operations INTEGER NOT NULL, incidents INTEGER NOT NULL,
 PRIMARY KEY(space_id,member_id)
);
CREATE TABLE notification_inbox_reads (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, event_key TEXT NOT NULL,
 occurred_at INTEGER NOT NULL, read_at INTEGER NOT NULL,
 PRIMARY KEY(space_id,member_id,event_key)
);
CREATE INDEX notification_recent_reads ON notification_inbox_reads(space_id,member_id,occurred_at);
