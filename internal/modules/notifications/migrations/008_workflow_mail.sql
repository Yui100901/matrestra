-- Existing inbox rules alone must never start email delivery.
ALTER TABLE notification_email ADD COLUMN workflow_mail INTEGER NOT NULL DEFAULT 0 CHECK (workflow_mail IN (0,1));
CREATE INDEX notification_workflow_members ON notification_email(space_id) WHERE workflow_mail=1;
