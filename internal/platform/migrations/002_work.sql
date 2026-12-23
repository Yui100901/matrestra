CREATE TABLE audit_records (
    seq INTEGER PRIMARY KEY AUTOINCREMENT,
    id TEXT NOT NULL UNIQUE,
    space_id TEXT NOT NULL,
    actor TEXT NOT NULL,
    subject TEXT NOT NULL,
    target TEXT NOT NULL,
    cause TEXT NOT NULL,
    action TEXT NOT NULL,
    outcome TEXT NOT NULL CHECK (outcome IN ('ok','denied','failed','unknown')),
    at INTEGER NOT NULL
);
CREATE INDEX audit_trace ON audit_records(space_id,cause,seq);

CREATE TABLE outbox (
    id TEXT NOT NULL,
    consumer TEXT NOT NULL,
    module TEXT NOT NULL,
    space_id TEXT NOT NULL,
    topic TEXT NOT NULL,
    target TEXT NOT NULL,
    cause TEXT NOT NULL,
    created_at INTEGER NOT NULL,
    available_at INTEGER NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    state TEXT NOT NULL CHECK(state IN ('pending','delivered','review','dismissed')),
    PRIMARY KEY(consumer,id)
);
CREATE INDEX outbox_due ON outbox(state,available_at);

CREATE TABLE inbox (
    consumer TEXT NOT NULL,
    message_id TEXT NOT NULL,
    received_at INTEGER NOT NULL,
    PRIMARY KEY(consumer,message_id),
    FOREIGN KEY(consumer,message_id) REFERENCES outbox(consumer,id)
);

CREATE TABLE jobs (
    id TEXT PRIMARY KEY NOT NULL,
    module TEXT NOT NULL,
    kind TEXT NOT NULL,
    space_id TEXT NOT NULL,
    actor TEXT NOT NULL,
    subject TEXT NOT NULL,
    target TEXT NOT NULL,
    cause TEXT NOT NULL,
    priority INTEGER NOT NULL CHECK(priority BETWEEN 0 AND 2),
    recovery TEXT NOT NULL CHECK(recovery IN ('retry','query','manual')),
    state TEXT NOT NULL CHECK(state IN ('queued','leased','done','review','verify','failed')),
    created_at INTEGER NOT NULL,
    due_at INTEGER NOT NULL,
    attempts INTEGER NOT NULL DEFAULT 0,
    holder TEXT NOT NULL DEFAULT '',
    generation INTEGER NOT NULL DEFAULT 0,
    lease_until INTEGER NOT NULL DEFAULT 0
);
CREATE INDEX jobs_due ON jobs(state,priority DESC,due_at,created_at);
CREATE INDEX jobs_expiry ON jobs(state,lease_until);
CREATE INDEX jobs_trace ON jobs(space_id,cause);
CREATE INDEX jobs_module ON jobs(module,state);

CREATE TABLE schedules (
    id TEXT PRIMARY KEY NOT NULL,
    module TEXT NOT NULL,
    kind TEXT NOT NULL,
    interval_ms INTEGER NOT NULL CHECK(interval_ms > 0),
    next_at INTEGER NOT NULL
);
