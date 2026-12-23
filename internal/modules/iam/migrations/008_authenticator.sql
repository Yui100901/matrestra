CREATE TABLE iam_pending_authenticators (
 session_id TEXT PRIMARY KEY NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 ciphertext BLOB NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE TABLE iam_authenticators (
 principal_id TEXT PRIMARY KEY NOT NULL REFERENCES principals(id),
 ciphertext BLOB NOT NULL,
 last_step INTEGER NOT NULL
);
