package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type serviceProfile struct {
	Tags         []string                    `json:"tags"`
	Repositories []api.ServiceRepository     `json:"repositories"`
	ServiceType  string                      `json:"serviceType"`
	Description  string                      `json:"description"`
	Addresses    []api.ProjectServiceAddress `json:"addresses"`
	Products     []string                    `json:"products"`
}

func projectServices(ctx context.Context, tx *sql.Tx, space, project string) ([]api.ProjectService, error) {
	rows, err := tx.QueryContext(ctx, "SELECT service,name,revision,profile FROM delivery_services WHERE space_id=? AND project_id=? AND removed=0 ORDER BY name,service", space, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ProjectService{}
	for rows.Next() {
		v := api.ProjectService{ProjectID: project}
		var raw []byte
		if err := rows.Scan(&v.Service, &v.Name, &v.Revision, &raw); err != nil {
			return nil, err
		}
		p := serviceProfile{ServiceType: "API"}
		if err := json.Unmarshal(raw, &p); err != nil {
			return nil, err
		}
		v.ServiceType, v.Description, v.Addresses, v.Products = p.ServiceType, p.Description, p.Addresses, p.Products
		v.Tags = p.Tags
		v.Repositories = p.Repositories
		out = append(out, v)
	}
	return out, rows.Err()
}

func (s *Service) ApplyProjectService(ctx context.Context, input api.ProjectServiceChange) (api.ProjectService, error) {
	out, err := s.SaveProjectService(ctx, input)
	return out.ProjectService, err
}

// A service is addressable by its immutable directory key. Deleting it
// requires detaching its current instances first. Historic graph snapshots
// never move to another host when the key is registered again.
func (s *Service) SaveProjectService(ctx context.Context, input api.ProjectServiceChange) (api.ProjectServiceResult, error) {
	in := input.ProjectService
	var created string
	err := s.Run(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.targets"); err != nil {
			return err
		}
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		if !domain.NormalizeService(&in) {
			return access.ErrInvalid
		}
		if !in.Remove && len(in.Repositories) > 0 {
			set, _, err := sources(ctx, tx, a.Space, in.ProjectID)
			if err != nil {
				return err
			}
			aliases := make(map[string]bool, len(set.Items))
			for _, r := range set.Items {
				aliases[r.Alias] = true
			}
			for _, r := range in.Repositories {
				if !aliases[r.Alias] {
					return access.ErrConflict
				}
			}
		}
		if input.Machine != nil {
			if in.Revision != 0 || in.Remove || input.RequestID == "" {
				return access.ErrInvalid
			}
			config := api.DeployConfig{ProjectID: in.ProjectID, Name: in.Name, Machine: *input.Machine, Service: in.Service}
			change, err := s.inspectTarget(ctx, tx, a, config)
			if err != nil {
				return err
			}
			change.Destination.Target.ID, err = access.CreationID(a, "delivery.targets", input.RequestID)
			if err != nil {
				return err
			}
			change.Destination.Target.Revision = 1
			if err = s.saveTarget(ctx, tx, a, change.Destination); err != nil {
				return err
			}
			created = change.Destination.Target.ID
		} else if input.RequestID != "" {
			return access.ErrInvalid
		}
		var previous int64
		var removed bool
		err := tx.QueryRowContext(ctx, "SELECT revision,removed FROM delivery_services WHERE space_id=? AND project_id=? AND service=?", a.Space, in.ProjectID, in.Service).Scan(&previous, &removed)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return err
		}
		if removed && in.Revision != 0 || !removed && previous != in.Revision {
			return access.ErrConflict
		}
		event := "delivery.targets"
		if in.Remove {
			var bound bool
			err = tx.QueryRowContext(ctx, `SELECT EXISTS(SELECT 1 FROM delivery_targets p WHERE space_id=? AND project_id=? AND removed=0
 AND revision=(SELECT MAX(revision) FROM delivery_targets WHERE space_id=p.space_id AND id=p.id)
 AND json_extract(CAST(snapshot AS TEXT),'$.Target.service')=?)`, a.Space, in.ProjectID, in.Service).Scan(&bound)
			if err != nil {
				return err
			}
			if bound {
				return access.ErrConflict
			}
			event = "delivery.service_remove"
		} else {
			for _, name := range in.Products {
				var exists bool
				if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_product_definitions WHERE space_id=? AND project_id=? AND name=? AND removed=0 UNION ALL SELECT 1 FROM delivery_image_definitions WHERE space_id=? AND project_id=? AND name=? AND removed=0)", a.Space, in.ProjectID, name, a.Space, in.ProjectID, name).Scan(&exists); err != nil {
					return err
				}
				if !exists {
					return access.ErrConflict
				}
			}
		}
		raw, err := json.Marshal(serviceProfile{
			ServiceType: in.ServiceType, Description: in.Description, Addresses: in.Addresses,
			Products: in.Products, Repositories: in.Repositories, Tags: in.Tags,
		})
		if err != nil {
			return err
		}
		in.Revision = previous + 1
		if err = insertedRevision(tx.ExecContext(ctx, `INSERT INTO delivery_services(space_id,project_id,service,name,revision,profile,removed)
 VALUES(?,?,?,?,?,?,?) ON CONFLICT(space_id,project_id,service) DO UPDATE SET
 name=excluded.name,revision=excluded.revision,profile=excluded.profile,removed=excluded.removed WHERE revision=?`,
			a.Space, in.ProjectID, in.Service, in.Name, in.Revision, string(raw), in.Remove, previous)); err != nil {
			return err
		}
		if in.Remove {
			if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_artifact_retention WHERE space_id=? AND project_id=? AND service=?", a.Space, in.ProjectID, in.Service); err != nil {
				return err
			}
			if err := retireExternalJobs(ctx, tx, a.Space, in.ProjectID, in.Service); err != nil {
				return err
			}
			if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_service_favorites WHERE space_id=? AND project_id=? AND service=?", a.Space, in.ProjectID, in.Service); err != nil {
				return err
			}
		}
		return s.Audit(ctx, tx, a, event, in.ProjectID+"."+in.Service)
	})
	if err != nil {
		return api.ProjectServiceResult{}, err
	}
	return api.ProjectServiceResult{ProjectService: in, FirstTargetID: created}, nil
}
