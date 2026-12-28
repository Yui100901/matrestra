package blob

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"io"
	"os"

	"github.com/Yui100901/matrestra/internal/platform/store"
)

// SnapshotFiles selects immutable streams from the snapshot alone. Old
// inline payloads are already in SQLite, including very large archives.
func SnapshotFiles(ctx context.Context, db *sql.DB, add store.SnapshotCopy) error {
	rows, err := db.QueryContext(ctx, `SELECT space_id,id,0,length(content),substr(content,1,?) FROM delivery_locks
 UNION ALL SELECT space_id,id,1,length(content),substr(content,1,?) FROM delivery_artifacts`, RefSize, RefSize)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var k Key
		var n int64
		var ref []byte
		if err := rows.Scan(&k.Space, &k.ID, &k.Artifact, &n, &ref); err != nil {
			return err
		}
		if Inline(ref) {
			continue
		}
		size, _, err := Describe(ref)
		if err != nil || n != int64(RefSize) {
			return ErrIntegrity
		}
		if err := add(directory, k.name(), func(f *os.File) error {
			r := &reader{ctx: ctx, file: f, remaining: size, expected: ref[RefSize-sha256.Size:], sum: sha256.New(), chunk: make([]byte, chunkSize)}
			if size == 0 {
				return r.finish()
			}
			_, err := io.Copy(io.Discard, r)
			return err
		}); err != nil {
			return err
		}
	}
	return rows.Err()
}
