-- Keep only the selected project, stage and actor plus opaque references.
-- Source modules re-authorize the actual task when a receipt is requested.
ALTER TABLE notification_email ADD COLUMN project_results INTEGER NOT NULL DEFAULT 0;
CREATE TABLE notification_project_selections (
 space_id TEXT NOT NULL, member_id TEXT NOT NULL, project_id TEXT NOT NULL, stage TEXT NOT NULL,
 actor BLOB NOT NULL,
 PRIMARY KEY(space_id,member_id,project_id,stage)
);
CREATE INDEX notification_project_listeners ON notification_project_selections(space_id,project_id,stage);
CREATE TABLE notification_project_results (
 id TEXT NOT NULL PRIMARY KEY, space_id TEXT NOT NULL, member_id TEXT NOT NULL, project_id TEXT NOT NULL,
 stage TEXT NOT NULL, provider TEXT NOT NULL, operation TEXT NOT NULL, at INTEGER NOT NULL, stamp TEXT NOT NULL,
 UNIQUE(space_id,member_id,provider,operation,stage)
);
CREATE INDEX notification_project_recent ON notification_project_results(space_id,member_id,at DESC,id DESC);
