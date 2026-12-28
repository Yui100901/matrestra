-- A pending freeze is withdrawn on a space stop without rewriting its
-- target revision, reviewer or signed group snapshot.
ALTER TABLE node_snapshots ADD COLUMN cancelled_at INTEGER;
