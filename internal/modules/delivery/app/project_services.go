package app

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func projectServices(ctx context.Context, tx *sql.Tx, space, project string) ([]api.ProjectService, error) {
	rows, err := tx.QueryContext(ctx, "SELECT service,name,revision FROM delivery_services WHERE space_id=? AND project_id=? ORDER BY name,service", space, project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []api.ProjectService{}
	for rows.Next() {
		v := api.ProjectService{ProjectID: project}
		if err := rows.Scan(&v.Service, &v.Name, &v.Revision); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Registering a logical service must not confer access to a machine or
// modify a deployment snapshot. Binding a server still goes through ApplyTarget.
func (s *Service) ApplyProjectService(ctx context.Context, in api.ProjectService) (api.ProjectService, error) {
	err := s.Run(ctx, "delivery.targets", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.targets"); err != nil {
			return err
		}
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		in.Name = strings.TrimSpace(in.Name)
		if !domain.ValidService(in.Service, in.Name) || in.Revision < 0 {
			return access.ErrInvalid
		}
		var err error
		if in.Revision == 0 {
			err = insertedRevision(tx.ExecContext(ctx, "INSERT INTO delivery_services(space_id,project_id,service,name,revision) VALUES(?,?,?,?,1) ON CONFLICT DO NOTHING", a.Space, in.ProjectID, in.Service, in.Name))
		} else {
			err = insertedRevision(tx.ExecContext(ctx, "UPDATE delivery_services SET name=?,revision=revision+1 WHERE space_id=? AND project_id=? AND service=? AND revision=?", in.Name, a.Space, in.ProjectID, in.Service, in.Revision))
		}
		if err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.targets", in.ProjectID+"."+in.Service)
	})
	if err != nil {
		return api.ProjectService{}, err
	}
	in.Revision++
	return in, nil
}
