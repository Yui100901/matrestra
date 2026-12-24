package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/catalog/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) resolvePin(ctx context.Context, tx *sql.Tx, space string, ref api.ResourceDocumentRef, grants docAccess) (api.ResourcePin, error) {
	origin, err := s.documentTarget(ctx, tx, space, ref.Resource, grants, false)
	if err != nil {
		return api.ResourcePin{}, err
	}
	const exact = versionSQL + " AND v.id=? AND v.version=? AND d.archived=0"
	v, err := readVersion(tx.QueryRowContext(ctx, exact, space, ref.Resource, ref.ID, ref.Version))
	if err != nil {
		return api.ResourcePin{}, err
	}
	return api.ResourcePin{From: origin.Name, Document: &v}, nil
}

func (s *Service) pins(ctx context.Context, tx *sql.Tx, space, destination string, grants docAccess, editable bool) ([]api.ResourcePin, error) {
	rows, err := tx.QueryContext(ctx, `SELECT id,source,document,version FROM catalog_pins
 WHERE space_id=? AND destination=? ORDER BY at DESC,id`, space, destination)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type pointer struct {
		id  string
		ref api.ResourceDocumentRef
	}
	var all []pointer
	for rows.Next() {
		var p pointer
		if err := rows.Scan(&p.id, &p.ref.Resource, &p.ref.ID, &p.ref.Version); err != nil {
			return nil, err
		}
		all = append(all, p)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	result := make([]api.ResourcePin, 0, len(all))
	for _, p := range all {
		v, err := s.resolvePin(ctx, tx, space, p.ref, grants)
		if errors.Is(err, access.ErrDenied) {
			// Destination editors can remove an inaccessible pointer, without
			// learning its source id, title, filename, version or author.
			if !editable {
				continue
			}
		} else if err != nil {
			return nil, err
		}
		v.ID = p.id
		result = append(result, v)
	}
	return result, nil
}

func (s *Service) pinTarget(ctx context.Context, tx *sql.Tx, space, id string, revision int64) (docAccess, error) {
	grants, err := s.documentRights(ctx, tx)
	if err != nil {
		return docAccess{}, err
	}
	r, err := s.documentTarget(ctx, tx, space, id, grants, true)
	if err != nil {
		return docAccess{}, err
	}
	if revision != r.Revision {
		return docAccess{}, access.ErrConflict
	}
	return grants, nil
}

func pinLink(space, id, target string) contract.Link {
	return contract.Link{Space: space, Owner: "catalog", Kind: "document", ID: id, Target: target, Revision: 1}
}

func (s *Service) Pin(ctx context.Context, in api.ResourcePinChange) error {
	if in.Destination == in.Resource || in.Version < 1 || !valid(in.ID) {
		return access.ErrInvalid
	}
	return s.Run(ctx, "catalog.pin", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		grants, err := s.pinTarget(ctx, tx, a.Space, in.Destination, in.Revision)
		if err != nil {
			return err
		}
		if _, err = s.resolvePin(ctx, tx, a.Space, in.ResourceDocumentRef, grants); err != nil {
			return err
		}
		var count, duplicate int
		if err := tx.QueryRowContext(ctx, `SELECT count(*),count(CASE WHEN source=? AND document=? AND version=? THEN 1 END)
 FROM catalog_pins WHERE space_id=? AND destination=?`, in.Resource, in.ID, in.Version, a.Space, in.Destination).Scan(&count, &duplicate); err != nil {
			return err
		}
		if duplicate != 0 {
			return access.ErrConflict
		}
		if count >= 32 {
			return access.ErrLimit
		}
		id := rand.Text()
		if _, err := tx.ExecContext(ctx, `INSERT INTO catalog_pins(space_id,id,destination,source,document,version,member_id,at)
 VALUES(?,?,?,?,?,?,?,?)`, a.Space, id, in.Destination, in.Resource, in.ID, in.Version, a.Member, s.Bus.Now().UnixMilli()); err != nil {
			return err
		}
		for _, target := range []string{in.Resource, in.Destination} {
			if err := Link(ctx, tx, pinLink(a.Space, id, target)); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, "catalog.pin", id)
	})
}

func (s *Service) Unpin(ctx context.Context, in api.ResourceUnpin) error {
	return s.Run(ctx, "catalog.unpin", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.pinTarget(ctx, tx, a.Space, in.Destination, in.Revision); err != nil {
			return err
		}
		var source string
		err := tx.QueryRowContext(ctx, "SELECT source FROM catalog_pins WHERE space_id=? AND id=? AND destination=?", a.Space, in.ID, in.Destination).Scan(&source)
		if errors.Is(err, sql.ErrNoRows) {
			return access.ErrConflict
		}
		if err != nil {
			return err
		}
		for _, target := range []string{source, in.Destination} {
			if err := Unlink(ctx, tx, pinLink(a.Space, in.ID, target)); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM catalog_pins WHERE space_id=? AND id=? AND destination=?", a.Space, in.ID, in.Destination); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "catalog.unpin", in.ID)
	})
}

func (s *Service) ArchiveDocument(ctx context.Context, in api.ResourceDocumentRef) error {
	return s.Run(ctx, "catalog.document_archive", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		grants, err := s.documentRights(ctx, tx)
		if err != nil {
			return err
		}
		if _, err = s.documentTarget(ctx, tx, a.Space, in.Resource, grants, true); err != nil {
			return err
		}
		result, err := tx.ExecContext(ctx, `UPDATE catalog_documents SET archived=1
 WHERE space_id=? AND resource_id=? AND id=? AND version=? AND archived=0
 AND NOT EXISTS(SELECT 1 FROM catalog_pins WHERE space_id=? AND source=? AND document=?)`,
			a.Space, in.Resource, in.ID, in.Version, a.Space, in.Resource, in.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n != 1 {
			return access.ErrConflict
		}
		return s.Audit(ctx, tx, a, "catalog.document_archive", in.ID)
	})
}
