package app

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func sameInstance(d deployment, target api.DeployTarget) bool {
	return d.Input.ProjectID == target.ProjectID && d.Target.ProjectID == target.ProjectID &&
		d.Input.TargetID == target.ID && d.Target.ID == target.ID && d.Target.Service == target.Service &&
		d.Target.Machine == target.Machine && domain.Physical(d.Target) == domain.Physical(target)
}

// Offsets and page boundaries refer to visible receipts. A busy sibling
// server must not push an authorized deployment off the end of the list.
func (s *Service) visibleDeployments(ctx context.Context, tx *sql.Tx, a access.Subject, q api.DeploymentQuery, environment string, limit int) ([]deployment, error) {
	visible := map[api.ProjectUse]bool{}
	var target api.DeployTarget
	if q.TargetID != "" {
		dst, err := loadDestination(ctx, tx, a.Space, q.TargetID)
		if err != nil {
			return nil, err
		}
		target = dst.Target
		if target.ProjectID != q.ProjectID || target.Revision != q.Revision {
			return nil, access.ErrConflict
		}
		if s.Use == nil || s.Use(ctx, tx, a, target.Machine) != nil {
			return nil, access.ErrDenied
		}
		visible[target.Machine] = true
	} else if s.Use == nil {
		return nil, nil
	}

	rows, err := tx.QueryContext(ctx, `SELECT id,snapshot FROM delivery_deployments
 WHERE space_id=? AND project_id=? AND (?='' OR json_extract(CAST(snapshot AS TEXT),'$.input.targetId')=?)
 ORDER BY created_at DESC,rowid DESC`, a.Space, q.ProjectID, q.TargetID, q.TargetID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []deployment
	for len(items) < limit && rows.Next() {
		var id string
		var raw []byte
		var d deployment
		if err = rows.Scan(&id, &raw); err != nil {
			return nil, err
		}
		if json.Unmarshal(raw, &d) != nil || d.ID != id || d.Actor.Space != a.Space || d.Input.ProjectID != q.ProjectID ||
			d.Target.ProjectID != q.ProjectID || d.Target.Machine.ProjectID != q.ProjectID || d.Target.ID != d.Input.TargetID {
			return nil, access.ErrConflict
		}
		machine := d.Target.Machine
		if (environment != "" && machine.Environment != environment) || (q.TargetID != "" && !sameInstance(d, target)) {
			continue
		}
		if _, ok := visible[machine]; !ok {
			visible[machine] = s.Use(ctx, tx, a, machine) == nil
		}
		if !visible[machine] {
			continue
		}
		if q.Offset > 0 {
			q.Offset--
			continue
		}
		items = append(items, d)
	}
	return items, rows.Err()
}

func (s *Service) Deployments(ctx context.Context, in api.DeploymentQuery) (api.DeploymentPage, error) {
	out := api.DeploymentPage{Items: []api.Deployment{}}
	err := s.LocalRead(ctx, "delivery.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Offset < 0 || len(in.TargetID) > 128 || (in.TargetID == "" && in.Revision != 0) || (in.TargetID != "" && in.Revision < 1) {
			return access.ErrInvalid
		}
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		const pageSize = 50
		rows, err := s.visibleDeployments(ctx, tx, a, in, "", pageSize+1)
		if err != nil {
			return err
		}
		out.More = len(rows) > pageSize
		for _, d := range rows[:min(len(rows), pageSize)] {
			out.Items = append(out.Items, d.Deployment)
		}
		return nil
	})
	if err != nil {
		return api.DeploymentPage{}, err
	}
	return out, nil
}
