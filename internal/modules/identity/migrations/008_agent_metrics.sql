ALTER TABLE device_sessions ADD COLUMN agent_metrics INTEGER NOT NULL DEFAULT 0 CHECK(agent_metrics IN (0,1));
