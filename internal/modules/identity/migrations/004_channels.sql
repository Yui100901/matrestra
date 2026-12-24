-- Existing sessions were all authenticated through HTTPS.
ALTER TABLE device_sessions ADD COLUMN channel TEXT NOT NULL DEFAULT 'https' CHECK(channel IN ('https','wss','mqtt'));
ALTER TABLE device_sessions ADD COLUMN link TEXT NOT NULL DEFAULT '';
ALTER TABLE device_sessions ADD COLUMN detached_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX device_links ON device_sessions(channel,link) WHERE ended_at IS NULL AND detached_at=0;
