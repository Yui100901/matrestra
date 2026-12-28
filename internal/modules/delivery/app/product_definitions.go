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
 WHERE space_id=? AND project_id=? AND removed=0 ORDER BY name`, a.Space, in.ID)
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
		if !domain.Products([]api.BuildProduct{in.Product}) || in.Revision < 0 || in.Remove && in.Revision == 0 ||
			in.Description != "" && !domain.ValidService(in.Product.Name, in.Description) {
			return access.ErrInvalid
		}
		var previous int64
		var removed bool
		err := tx.QueryRowContext(ctx, "SELECT revision,removed FROM delivery_product_definitions WHERE space_id=? AND project_id=? AND name=?", a.Space, in.ProjectID, in.Product.Name).Scan(&previous, &removed)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if removed && in.Revision != 0 || !removed && in.Revision != previous {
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
		err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_product_definitions
 (space_id,project_id,name,kind,path,description,revision,removed) VALUES (?,?,?,?,?,?,?,?)
 ON CONFLICT(space_id,project_id,name) DO UPDATE SET kind=excluded.kind,path=excluded.path,
 description=excluded.description,revision=excluded.revision,removed=excluded.removed
 WHERE revision=?`, a.Space, in.ProjectID, in.Product.Name, in.Product.Kind, in.Product.Path, in.Description, in.Revision, in.Remove, previous))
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
