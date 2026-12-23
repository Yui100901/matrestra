-- Only the optional sample owns the synthetic review state and its effects.
CREATE TABLE sample_reviews (
    space_id TEXT NOT NULL,
    id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    target_id TEXT NOT NULL,
    target_revision INTEGER NOT NULL,
    project TEXT NOT NULL,
    environment TEXT NOT NULL,
    node TEXT NOT NULL,
    object_id TEXT NOT NULL,
    requester TEXT NOT NULL,
    approver TEXT NOT NULL,
    state TEXT NOT NULL CHECK(state IN ('pending','approved','consumed')),
    expires_at INTEGER NOT NULL,
    PRIMARY KEY(space_id,id),
    CHECK((state='pending' AND approver='') OR (state<>'pending' AND approver<>'' AND approver<>requester))
);
