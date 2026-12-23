CREATE TABLE module_plans (
    token_hash TEXT PRIMARY KEY NOT NULL,
    module TEXT NOT NULL REFERENCES module_states(module),
    enable INTEGER NOT NULL CHECK(enable IN(0,1)),
    fingerprint TEXT NOT NULL,
    expires_at INTEGER NOT NULL
);
CREATE INDEX module_plan_expiry ON module_plans(expires_at);

CREATE TABLE module_requests (
    module TEXT NOT NULL REFERENCES module_states(module),
    space_id TEXT NOT NULL,
    id TEXT NOT NULL,
    actor TEXT NOT NULL,
    subject TEXT NOT NULL,
    cause TEXT NOT NULL,
    admitted_at INTEGER NOT NULL,
    received_at INTEGER,
    abandoned_at INTEGER,
    UNIQUE(id),
    CHECK(abandoned_at IS NULL OR received_at IS NULL),
    PRIMARY KEY(module,space_id,id)
);
CREATE INDEX module_outstanding ON module_requests(module,received_at);
