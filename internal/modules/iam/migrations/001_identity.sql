CREATE TABLE iam_setup (
    singleton INTEGER PRIMARY KEY CHECK (singleton = 1),
    token_hash BLOB,
    valid_until INTEGER NOT NULL DEFAULT 0,
    completed_at INTEGER
);
INSERT INTO iam_setup(singleton) VALUES (1);

CREATE TABLE spaces (
    id TEXT PRIMARY KEY NOT NULL,
    slug TEXT NOT NULL UNIQUE COLLATE NOCASE,
    name TEXT NOT NULL,
    revision INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE principals (
    id TEXT PRIMARY KEY NOT NULL,
    kind TEXT NOT NULL CHECK (kind IN ('person','automation','application','device')),
    person_id TEXT REFERENCES principals(id),
    enabled INTEGER NOT NULL DEFAULT 1 CHECK(enabled IN (0,1)),
    password_salt BLOB,
    password_hash BLOB,
    must_change INTEGER NOT NULL CHECK (must_change IN (0,1)),
    epoch INTEGER NOT NULL DEFAULT 1,
    CHECK ((kind='person' AND person_id=id AND password_hash IS NOT NULL AND password_salt IS NOT NULL)
        OR (kind<>'person' AND password_hash IS NULL AND password_salt IS NULL AND must_change=0))
);

CREATE TABLE memberships (
    id TEXT PRIMARY KEY NOT NULL,
    space_id TEXT NOT NULL REFERENCES spaces(id),
    principal_id TEXT NOT NULL REFERENCES principals(id),
    handle TEXT NOT NULL COLLATE NOCASE,
    display_name TEXT NOT NULL,
    enabled INTEGER NOT NULL DEFAULT 1 CHECK (enabled IN (0,1)),
    revision INTEGER NOT NULL DEFAULT 1,
    UNIQUE (space_id, handle),
    UNIQUE (space_id, principal_id),
    UNIQUE (space_id, id)
);
CREATE INDEX iam_members_by_person ON memberships(principal_id,enabled);

CREATE TABLE sessions (
    token_hash BLOB PRIMARY KEY NOT NULL,
    id TEXT NOT NULL UNIQUE,
    member_id TEXT NOT NULL REFERENCES memberships(id),
    epoch INTEGER NOT NULL,
    created_at INTEGER NOT NULL,
    expires_at INTEGER NOT NULL,
    CHECK (expires_at > created_at)
);
CREATE INDEX iam_sessions_by_member ON sessions(member_id);
CREATE INDEX iam_sessions_expiry ON sessions(expires_at);

CREATE TABLE sign_in_limits (
    key_hash BLOB PRIMARY KEY NOT NULL,
    failures INTEGER NOT NULL,
    retry_at INTEGER NOT NULL
);
CREATE INDEX iam_limits_expiry ON sign_in_limits(retry_at);
