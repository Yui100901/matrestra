ALTER TABLE notification_email ADD COLUMN minimum TEXT NOT NULL DEFAULT 'normal'
 CHECK (minimum IN ('normal','warning','failure'));
