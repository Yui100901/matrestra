-- A personal preference only. Names, statuses, event bodies and permissions
-- are re-read from the active project and workflow providers.
ALTER TABLE notification_subscriptions ADD COLUMN workflows TEXT NOT NULL DEFAULT '[]';
