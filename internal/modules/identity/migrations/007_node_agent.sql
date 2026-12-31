-- A generic device session on a server asset is not an agent connection.
ALTER TABLE device_sessions ADD COLUMN node_agent INTEGER NOT NULL DEFAULT 0 CHECK(node_agent IN (0,1));
CREATE INDEX device_agent_history ON device_sessions(device_id,key_version,generation DESC) WHERE node_agent=1;
