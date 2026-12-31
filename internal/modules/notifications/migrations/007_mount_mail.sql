-- Existing device, service and inbox subscriptions do not opt users in.
ALTER TABLE notification_email ADD COLUMN mounts INTEGER NOT NULL DEFAULT 0 CHECK (mounts IN (0,1));
CREATE INDEX notification_mount_members ON notification_email(space_id) WHERE mounts=1;
