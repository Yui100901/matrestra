ALTER TABLE device_sessions ADD COLUMN agent_diagnostics INTEGER NOT NULL DEFAULT 0 CHECK(agent_diagnostics IN (0,1));
