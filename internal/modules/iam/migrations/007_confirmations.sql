-- The requester receives the random bearer only once. Neither its clear
-- value, the password nor the sensitive command is persisted.
CREATE TABLE iam_confirmations (
 token_hash BLOB PRIMARY KEY NOT NULL,
 session_id TEXT NOT NULL REFERENCES sessions(id) ON DELETE CASCADE,
 operation TEXT NOT NULL,
 permission TEXT NOT NULL,
 command_mac BLOB NOT NULL,
 expires_at INTEGER NOT NULL
);
CREATE INDEX iam_confirmation_expiry ON iam_confirmations(expires_at);
CREATE INDEX iam_confirmation_session ON iam_confirmations(session_id);
