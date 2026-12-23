CREATE TABLE module_states (
    module TEXT PRIMARY KEY NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('enabled','draining','disabled')),
    revision INTEGER NOT NULL CHECK(revision > 0),
    updated_at INTEGER NOT NULL
);
