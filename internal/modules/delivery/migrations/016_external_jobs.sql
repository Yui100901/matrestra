CREATE TABLE delivery_external_jobs (
 id TEXT PRIMARY KEY, space_id TEXT NOT NULL, project_id TEXT NOT NULL, service TEXT NOT NULL,
 name TEXT NOT NULL, cron TEXT NOT NULL, zone TEXT NOT NULL, grace INTEGER NOT NULL,
 revision INTEGER NOT NULL, enabled INTEGER NOT NULL, retired INTEGER NOT NULL DEFAULT 0,
 actor BLOB NOT NULL, digest BLOB, next_due INTEGER NOT NULL, wake_at INTEGER NOT NULL,
 last_received INTEGER NOT NULL DEFAULT 0, last_success INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX delivery_external_service ON delivery_external_jobs(space_id,project_id,service,retired,name);
CREATE INDEX delivery_external_due ON delivery_external_jobs(wake_at,id) WHERE enabled=1 AND retired=0;

CREATE TABLE delivery_external_cycles (
 job_id TEXT NOT NULL, due INTEGER NOT NULL, deadline INTEGER NOT NULL, state TEXT NOT NULL,
 abnormal_at INTEGER NOT NULL DEFAULT 0, recovered_at INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(job_id,due)
);
CREATE INDEX delivery_external_pending ON delivery_external_cycles(job_id,state,deadline);
CREATE TABLE delivery_external_receipts (
 id TEXT PRIMARY KEY, job_id TEXT NOT NULL, run_key BLOB, run_label TEXT NOT NULL,
 planned_at INTEGER NOT NULL, due INTEGER NOT NULL, result TEXT NOT NULL, summary TEXT NOT NULL,
 received_at INTEGER NOT NULL, UNIQUE(job_id,run_key)
);
CREATE INDEX delivery_external_recent ON delivery_external_receipts(job_id,received_at DESC,id);

CREATE TABLE delivery_external_subscriptions (
 job_id TEXT NOT NULL, member_id TEXT NOT NULL, actor BLOB NOT NULL, PRIMARY KEY(job_id,member_id)
);
-- A cycle creates at most one alert and one recovery per subscriber.
CREATE TABLE delivery_external_notices (
 job_id TEXT NOT NULL, member_id TEXT NOT NULL, due INTEGER NOT NULL, recovery INTEGER NOT NULL,
 kind TEXT NOT NULL, at INTEGER NOT NULL, PRIMARY KEY(job_id,member_id,due,recovery)
);
CREATE INDEX delivery_external_inbox ON delivery_external_notices(member_id,at DESC);
