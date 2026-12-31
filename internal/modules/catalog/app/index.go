// Package app maintains the safe resource projection. All changes come from
// the owning modules in the writer transaction of the underlying change.
package app

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

var id = regexp.MustCompile(`^[A-Za-z0-9_.:-]{1,128}$`)

func valid(values ...string) bool {
	for _, value := range values {
		if !id.MatchString(value) {
			return false
		}
	}
	return true
}

func Index(ctx context.Context, tx *sql.Tx, space string, v api.Resource) error {
	sc := v.Scope
	if !valid(space, v.ID, v.Owner, v.Kind, sc.Project, sc.Environment, sc.Node, sc.Object) || v.Revision < 1 ||
		v.Name == "" || strings.TrimSpace(v.Name) != v.Name || utf8.RuneCountInString(v.Name) > 100 || strings.IndexFunc(v.Name, unicode.IsControl) >= 0 {
		return access.ErrInvalid
	}
	if v.Retired {
		busy, err := Referenced(ctx, tx, space, v.ID)
		if err != nil {
			return err
		}
		if busy {
			return access.ErrConflict
		}
	}
	// Keys, kind, owning module and the full authorization tuple cannot be
	// rebound. A tombstone cannot be overwritten by a late projection.
	res, err := tx.ExecContext(ctx, `INSERT INTO catalog_entries
 (space_id,id,owner,kind,name,project,environment,node,object_id,revision,retired,updated_at)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,id) DO UPDATE SET name=excluded.name,revision=excluded.revision,retired=excluded.retired,updated_at=excluded.updated_at
 WHERE catalog_entries.retired=0 AND catalog_entries.revision<excluded.revision
 AND catalog_entries.owner=excluded.owner AND catalog_entries.kind=excluded.kind
 AND catalog_entries.project=excluded.project AND catalog_entries.environment=excluded.environment
 AND catalog_entries.node=excluded.node AND catalog_entries.object_id=excluded.object_id`, space, v.ID, v.Owner, v.Kind, v.Name, sc.Project, sc.Environment, sc.Node, sc.Object, v.Revision, v.Retired, v.UpdatedAt)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

// Link and Unlink store only a stable pointer. The owner must resolve the
// principal's authority for the reference and match its current revision.
func Link(ctx context.Context, tx *sql.Tx, x contract.Link) error {
	if !valid(x.Space, x.Owner, x.Kind, x.ID, x.Target) || x.Revision < 1 {
		return access.ErrInvalid
	}
	var n int
	err := tx.QueryRowContext(ctx, "SELECT 1 FROM catalog_entries WHERE space_id=? AND id=? AND retired=0", x.Space, x.Target).Scan(&n)
	if errors.Is(err, sql.ErrNoRows) {
		return access.ErrDenied
	}
	if err != nil {
		return err
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO catalog_links VALUES(?,?,?,?,?,?)
 ON CONFLICT(space_id,owner,kind,id,target) DO UPDATE SET revision=excluded.revision
 WHERE catalog_links.revision<excluded.revision`, x.Space, x.ID, x.Owner, x.Kind, x.Target, x.Revision)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

func Unlink(ctx context.Context, tx *sql.Tx, x contract.Link) error {
	res, err := tx.ExecContext(ctx, `DELETE FROM catalog_links
 WHERE space_id=? AND id=? AND owner=? AND kind=? AND target=? AND revision=?`, x.Space, x.ID, x.Owner, x.Kind, x.Target, x.Revision)
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n != 1 {
		return access.ErrConflict
	}
	return nil
}

// Referenced deliberately reveals no source names, data or counts to
// callers without access to the referencing domain.
func Referenced(ctx context.Context, tx *sql.Tx, space, target string) (bool, error) {
	var yes bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_links WHERE space_id=? AND target=?)`, space, target).Scan(&yes)
	return yes, err
}

// ReferenceDigest pins the incoming links for a writer that must detect
// a replaced link even when Referenced stays true. Empty means unreferenced.
// The digest stays inside the review transaction and ticket binding.
func ReferenceDigest(ctx context.Context, tx *sql.Tx, space, target string) (string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT owner,kind,id,revision FROM catalog_links
 WHERE space_id=? AND target=? ORDER BY owner,kind,id`, space, target)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	h := sha256.New()
	enc := json.NewEncoder(h)
	found := false
	for rows.Next() {
		var owner, kind, id string
		var revision int64
		if err := rows.Scan(&owner, &kind, &id, &revision); err != nil {
			return "", err
		}
		if err := enc.Encode([]any{owner, kind, id, revision}); err != nil {
			return "", err
		}
		found = true
	}
	if !found || rows.Err() != nil {
		return "", rows.Err()
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// ReferencedBy lets the asset owner reject an incompatible revision without
// exposing any identity or session information in a preview.
func ReferencedBy(ctx context.Context, tx *sql.Tx, space, target, owner string) (bool, error) {
	var yes bool
	err := tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM catalog_links WHERE space_id=? AND target=? AND owner=?)`, space, target, owner).Scan(&yes)
	return yes, err
}
