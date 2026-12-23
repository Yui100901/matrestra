-- name: Instance :one
SELECT instance_id, key_check, frozen FROM platform_instance WHERE id = 1;

-- name: Ledger :many
SELECT * FROM platform_migrations ORDER BY module, version;

-- name: RecordMigration :exec
INSERT INTO platform_migrations(module, version, dependencies, checksum, applied_at)
VALUES (?, ?, ?, ?, ?);

-- name: SetFrozen :exec
UPDATE platform_instance SET frozen = ? WHERE id = 1;
