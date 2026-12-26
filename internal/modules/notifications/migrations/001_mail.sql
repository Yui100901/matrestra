CREATE TABLE notification_smtp (
 space_id TEXT PRIMARY KEY, revision INTEGER NOT NULL, enabled INTEGER NOT NULL,
 settings BLOB NOT NULL, owner BLOB NOT NULL, reference_id TEXT NOT NULL, stamp TEXT NOT NULL
);
CREATE TABLE notification_email (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, actor BLOB NOT NULL, revision INTEGER NOT NULL,
 verified BLOB, pending BLOB, nonce TEXT NOT NULL DEFAULT '', expires_at INTEGER NOT NULL DEFAULT 0,
 attempts INTEGER NOT NULL DEFAULT 0, requested_at INTEGER NOT NULL DEFAULT 0, channel INTEGER NOT NULL DEFAULT 0,
 devices INTEGER NOT NULL DEFAULT 0, services INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(space_id,member_id)
);
CREATE INDEX notification_service_members ON notification_email(space_id) WHERE services=1;
CREATE TABLE notification_mail (
 seq INTEGER PRIMARY KEY, id TEXT NOT NULL UNIQUE, space_id TEXT NOT NULL, member_id TEXT NOT NULL,
 kind TEXT NOT NULL, source_id TEXT NOT NULL, target TEXT NOT NULL, stamp TEXT NOT NULL,
 channel INTEGER NOT NULL, revision INTEGER NOT NULL, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL,
 state TEXT NOT NULL, reason TEXT NOT NULL DEFAULT '', attempts INTEGER NOT NULL DEFAULT 0,
 next_at INTEGER NOT NULL, job_id TEXT NOT NULL DEFAULT '',
 UNIQUE(space_id,member_id,kind,source_id)
);
CREATE INDEX notification_member_queue ON notification_mail(space_id,member_id,seq DESC);
CREATE INDEX notification_admin_queue ON notification_mail(space_id,seq DESC);
CREATE INDEX notification_schedule ON notification_mail(next_at,seq) WHERE state='queued';
CREATE INDEX notification_inflight ON notification_mail(job_id) WHERE state='sending';
CREATE INDEX notification_recent ON notification_mail(space_id,kind,created_at);
