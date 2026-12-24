CREATE TABLE delivery_hooks (
 id TEXT PRIMARY KEY, space_id TEXT NOT NULL, project_id TEXT NOT NULL,
 alias TEXT NOT NULL, method TEXT NOT NULL, revision INTEGER NOT NULL, snapshot BLOB NOT NULL,
 next_at INTEGER NOT NULL, last_sha TEXT NOT NULL,
 UNIQUE(space_id,project_id,alias,method)
);
CREATE INDEX delivery_poll ON delivery_hooks(next_at) WHERE next_at>0;
CREATE TABLE delivery_receipts (
 tracking TEXT PRIMARY KEY, space_id TEXT NOT NULL, project_id TEXT NOT NULL, alias TEXT NOT NULL,
 hook_id TEXT NOT NULL, revision INTEGER NOT NULL, method TEXT NOT NULL, delivery TEXT NOT NULL,
 digest TEXT NOT NULL, at INTEGER NOT NULL, decision TEXT NOT NULL, result TEXT NOT NULL,
 commit_id TEXT NOT NULL, lock_id TEXT NOT NULL, job TEXT NOT NULL, run_id TEXT NOT NULL,
 UNIQUE(space_id,project_id,alias,delivery)
);
CREATE INDEX delivery_body ON delivery_receipts(hook_id,digest);
CREATE INDEX delivery_timeline ON delivery_receipts(space_id,project_id,at DESC);
CREATE INDEX delivery_run ON delivery_receipts(space_id,run_id);
CREATE TABLE delivery_aliases (
 space_id TEXT NOT NULL, project_id TEXT NOT NULL, alias TEXT NOT NULL, delivery TEXT NOT NULL, digest TEXT NOT NULL,
 tracking TEXT NOT NULL REFERENCES delivery_receipts(tracking),
 PRIMARY KEY(space_id,project_id,alias,delivery)
);
CREATE TABLE delivery_replies (
 seq INTEGER PRIMARY KEY, space_id TEXT NOT NULL, project_id TEXT NOT NULL, alias TEXT NOT NULL,
 delivery TEXT NOT NULL, at INTEGER NOT NULL, decision TEXT NOT NULL, tracking TEXT NOT NULL
);
CREATE INDEX delivery_failed ON delivery_replies(space_id,project_id,at DESC);
