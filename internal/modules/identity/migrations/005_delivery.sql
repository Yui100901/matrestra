ALTER TABLE device_sessions ADD COLUMN delivery TEXT NOT NULL DEFAULT '' CHECK(delivery IN ('','issued','received','returned'));
ALTER TABLE device_sessions ADD COLUMN delivery_at INTEGER NOT NULL DEFAULT 0;
