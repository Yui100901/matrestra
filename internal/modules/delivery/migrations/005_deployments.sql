CREATE TABLE delivery_targets (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL,
 revision INTEGER NOT NULL, snapshot BLOB NOT NULL, PRIMARY KEY(space_id,id,revision)
);
CREATE INDEX delivery_targets_project ON delivery_targets(space_id,project_id,id,revision);
CREATE TABLE delivery_plans (
 space_id TEXT NOT NULL, id TEXT NOT NULL, artifact_id TEXT NOT NULL, expires_at INTEGER NOT NULL,
 snapshot BLOB NOT NULL, PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_plan_expiry ON delivery_plans(expires_at);
CREATE TABLE delivery_deployments (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, id TEXT NOT NULL, job TEXT NOT NULL,
 created_at INTEGER NOT NULL, phase TEXT NOT NULL, status TEXT NOT NULL, snapshot BLOB NOT NULL,
 PRIMARY KEY(space_id,id)
);
CREATE INDEX delivery_recent_deployments ON delivery_deployments(space_id,project_id,created_at,id);
CREATE INDEX delivery_deployment_job ON delivery_deployments(space_id,job);
-- Keys intentionally omit workspace and project aliases.
CREATE TABLE delivery_mutex (
 physical TEXT NOT NULL PRIMARY KEY, space_id TEXT NOT NULL, deployment TEXT NOT NULL
);
CREATE TABLE delivery_live (
 physical TEXT NOT NULL PRIMARY KEY, baseline BLOB NOT NULL
);
