package app

import (
	"bytes"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"

	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/store"
)

// ImageSnapshotSource needs no live service, SSH credentials or recovery
// sweep. In particular, a backup must never remove an unreferenced file.
func ImageSnapshotSource(key []byte) (store.SnapshotSource, error) {
	box, err := packageCipher(key)
	if err != nil {
		return nil, err
	}
	return (&Service{box: box}).SnapshotFiles, nil
}

// SnapshotFiles verifies each committed external image against the sealed
// header and digest in the same database copy. No connection to Docker.
func (s *Service) SnapshotFiles(ctx context.Context, db *sql.DB, add store.SnapshotCopy) error {
	rows, err := db.QueryContext(ctx, `SELECT p.space_id,p.project_id,p.id,p.digest,length(p.ciphertext),substr(p.ciphertext,1,512),o.snapshot
 FROM containers_packages p LEFT JOIN containers_operations o
 ON o.space_id=p.space_id AND o.id=p.id AND o.project_id=p.project_id AND o.state='success' WHERE p.kind='export'`)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var space, project, id, digest string
		var length int64
		var sealed, raw []byte
		if err := rows.Scan(&space, &project, &id, &digest, &length, &sealed, &raw); err != nil {
			return err
		}
		var o operation
		if json.Unmarshal(raw, &o) != nil || o.ID != id || o.PackageID != id || o.Kind != "export" || o.State != "success" || o.Bytes <= 0 ||
			o.ProjectID != project || o.Binding.Actor.Space != space || o.Digest != digest || !domain.Digest(digest) || !domain.Digest(o.Manifest) {
			return store.ErrSnapshot
		}
		if length == o.Bytes+int64(s.box.Overhead()) {
			// Monolithic packages predate the immutable file store.
			continue
		}
		header, err := s.box.Open(nil, nil, sealed, contextData(o))
		if err != nil || length != int64(len(sealed)) || !bytes.Equal(header, imageHeader(o)) {
			return store.ErrSnapshot
		}
		if err := add(imageDirectory, imageFile(space, project, id), func(f *os.File) error {
			h := sha256.New()
			n, err := io.Copy(h, domain.OpenBlocks(ctx, f, s.box, imageScope(o), o.Bytes))
			if err != nil || n != o.Bytes || "sha256:"+hex.EncodeToString(h.Sum(nil)) != digest {
				return store.ErrSnapshot
			}
			return nil
		}); err != nil {
			return err
		}
	}
	return rows.Err()
}
