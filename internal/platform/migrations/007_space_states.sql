-- Spaces created before this change are active until explicitly paused.
CREATE TABLE platform_space_states (
 space_id TEXT PRIMARY KEY NOT NULL,
 state TEXT NOT NULL CHECK(state IN ('active','draining','archived')),
 changed_at INTEGER NOT NULL,
 resumed_at INTEGER NOT NULL DEFAULT 0
) STRICT;

-- A lease admitted before a stop can settle its existing receipt, but
-- cannot start a new external effect or retry after a later resume.
ALTER TABLE jobs ADD COLUMN stopped INTEGER NOT NULL DEFAULT 0 CHECK(stopped IN (0,1));
CREATE INDEX jobs_space_state ON jobs(space_id,state);
CREATE INDEX events_space_state ON outbox(space_id,state);
CREATE INDEX requests_space_open ON module_requests(space_id) WHERE received_at IS NULL AND abandoned_at IS NULL;
