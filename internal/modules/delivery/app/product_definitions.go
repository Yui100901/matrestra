package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/projects/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) ProductDefinitions(ctx context.Context, in api.ProjectRef) (api.ProductDefinitions, error) {
	out := api.ProductDefinitions{Items: []api.ProductDefinition{}}
	err := s.LocalRead(ctx, "delivery.artifacts", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ID, "delivery.artifacts"); err != nil {
			return err
		}
		out.CanManage = s.Demand(ctx, tx, "delivery.configure", contract.Scope(in.ID)) == nil
		rows, err := tx.QueryContext(ctx, `SELECT name, kind, path, description, revision FROM delivery_product_definitions
 WHERE space_id=? AND project_id=? AND removed=0
 UNION ALL SELECT name,'image','',description,revision FROM delivery_image_definitions WHERE space_id=? AND project_id=? AND removed=0
 ORDER BY name`, a.Space, in.ID, a.Space, in.ID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v := api.ProductDefinition{ProjectID: in.ID}
			if err := rows.Scan(&v.Product.Name, &v.Product.Kind, &v.Product.Path, &v.Description, &v.Revision); err != nil {
				return err
			}
			out.Items = append(out.Items, v)
		}
		return rows.Err()
	})
	if err != nil {
		return api.ProductDefinitions{}, err
	}
	return out, nil
}

// Keep revision numbers monotone across removal and re-registration. Changes
// do not alter previously published graphs or prune any stored artifact.
func (s *Service) ApplyProductDefinition(ctx context.Context, in api.ProductDefinition) (api.ProductDefinition, error) {
	err := s.Run(ctx, "delivery.configure", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		if err := s.Demand(ctx, tx, "delivery.configure", contract.Scope(in.ProjectID)); err != nil {
			return err
		}
		in.Description = strings.TrimSpace(in.Description)
		valid := domain.Products([]api.BuildProduct{in.Product})
		if in.Product.Kind == "image" {
			valid = domain.Alias(in.Product.Name) && in.Product.Path == ""
		}
		if !valid || in.Revision < 0 || in.Remove && in.Revision == 0 ||
			in.Description != "" && !domain.ValidService(in.Product.Name, in.Description) {
			return access.ErrInvalid
		}
		var previous int64
		var removed bool
		var kind string
		err := tx.QueryRowContext(ctx, `SELECT revision,removed,kind FROM delivery_product_definitions WHERE space_id=? AND project_id=? AND name=?
 UNION ALL SELECT revision,removed,'image' FROM delivery_image_definitions WHERE space_id=? AND project_id=? AND name=?
 ORDER BY revision DESC LIMIT 1`, a.Space, in.ProjectID, in.Product.Name, a.Space, in.ProjectID, in.Product.Name).Scan(&previous, &removed, &kind)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if removed && in.Revision != 0 || !removed && in.Revision != previous {
			return access.ErrConflict
		}
		if !removed && previous != 0 && (kind == "image") != (in.Product.Kind == "image") {
			return access.ErrConflict
		}
		if in.Remove {
			services, err := projectServices(ctx, tx, a.Space, in.ProjectID)
			if err != nil {
				return err
			}
			for _, v := range services {
				if slices.Contains(v.Products, in.Product.Name) {
					return access.ErrConflict
				}
			}
		}
		in.Revision = previous + 1
		if in.Product.Kind == "image" {
			err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_image_definitions(space_id,project_id,name,description,revision,removed) VALUES (?,?,?,?,?,?)
 ON CONFLICT(space_id,project_id,name) DO UPDATE SET description=excluded.description,revision=excluded.revision,removed=excluded.removed
 WHERE revision=? OR (removed=1 AND revision<?)`, a.Space, in.ProjectID, in.Product.Name, in.Description, in.Revision, in.Remove, previous, previous))
		} else {
			err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_product_definitions
 (space_id,project_id,name,kind,path,description,revision,removed) VALUES (?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,project_id,name) DO UPDATE SET kind=excluded.kind,path=excluded.path,
 description=excluded.description,revision=excluded.revision,removed=excluded.removed
 WHERE revision=? OR (removed=1 AND revision<?)`, a.Space, in.ProjectID, in.Product.Name, in.Product.Kind, in.Product.Path, in.Description, in.Revision, in.Remove, previous, previous))
		}
		if err != nil {
			return err
		}
		event := "delivery.product_save"
		if in.Remove {
			event = "delivery.product_remove"
		}
		return s.Audit(ctx, tx, a, event, in.ProjectID+"."+in.Product.Name)
	})
	if err != nil {
		return api.ProductDefinition{}, err
	}
	return in, nil
}

// VerifiedImageDefinition keeps file collection and image registration
// separate. Recheck the exact project and revision during graph dispatch.
func (s *Service) VerifiedImageDefinition(ctx context.Context, tx *sql.Tx, a access.Subject, project, name string, revision int64) error {
	if !domain.Alias(name) || revision <= 0 {
		return access.ErrDenied
	}
	if _, err := s.authorize(ctx, tx, a, project, "delivery.artifacts"); err != nil {
		return err
	}
	var found bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_image_definitions WHERE space_id=? AND project_id=? AND name=? AND revision=? AND removed=0)", a.Space, project, name, revision).Scan(&found); err != nil {
		return err
	}
	if !found {
		return access.ErrDenied
	}
	return nil
}
