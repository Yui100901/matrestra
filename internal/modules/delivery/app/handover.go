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

type handoverGate struct {
	Resource string
	Graph    api.GraphRef
}

func graphResource(space, id string) string    { return "graph." + space + "." + id }
func targetResource(t api.DeployTarget) string { return "target." + domain.Physical(t) }

// A handover only closes the tested graph(s) and, for a cross-host job,
// the exact physical test path. A different alias must not evade a freeze.
func gateAllows(ctx context.Context, tx *sql.Tx, resource, space, project string, g api.GraphRef) error {
	var allowed bool
	err := tx.QueryRowContext(ctx, `SELECT enabled=1 AND space_id=? AND project_id=? AND graph_id=? AND version=?
 FROM delivery_handover WHERE resource=?`, space, project, g.ID, g.Version, resource).Scan(&allowed)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	if !allowed {
		return access.ErrDenied
	}
	return nil
}

func (s *Service) rehearsalGates(ctx context.Context, tx *sql.Tx, a access.Subject, j api.JobMigration, c api.MigrationChange) ([]handoverGate, error) {
	w := j.Witness
	if w == nil || j.Comparison == nil || len(j.Blockers) > 0 || s.Graph == nil {
		return nil, access.ErrConflict
	}
	// Freeze first, even when permissions, versions or the state of
	// external systems have changed since the handover.
	if c.Action == "freeze_new" {
		if c.Check != nil {
			return nil, access.ErrInvalid
		}
		return nil, nil
	}
	if c.Check == nil || !domain.ValidCheckpoint(*c.Check) {
		return nil, access.ErrInvalid
	}
	start := c.Action == "freeze_old" || c.Action == "enable_new"
	if start {
		live, issues, err := s.compareJob(ctx, tx, a, j, *j.Comparison)
		if err != nil {
			return nil, err
		}
		if len(issues) != 0 || live != *w {
			return nil, access.ErrConflict
		}
	}
	graphs := []api.GraphRef{{ID: w.GraphID, Version: w.Version}}
	if w.DeployGraphID != "" && w.DeployGraphID != w.GraphID {
		graphs = append(graphs, api.GraphRef{ID: w.DeployGraphID, Version: w.DeployVersion})
	}
	var gates []handoverGate
	for _, g := range graphs {
		if err := pendingBuilds(ctx, tx, a.Space, j.ProjectID, g.ID); err != nil {
			return nil, err
		}
		if err := s.Graph.Quiescent(ctx, tx, a, g, start); err != nil {
			return nil, err
		}
		gates = append(gates, handoverGate{Resource: graphResource(a.Space, g.ID), Graph: g})
	}
	if w.DeploymentID != "" {
		d, err := loadDispatch(ctx, tx, a.Space, w.DeploymentID)
		if err != nil {
			return nil, err
		}
		if d.Target.Stage != "test" || d.Input.ProjectID != j.ProjectID || d.Target.ID != w.TargetID {
			return nil, access.ErrDenied
		}
		if err = free(ctx, tx, d); err != nil {
			return nil, err
		}
		if start {
			dst, err := loadDestination(ctx, tx, a.Space, w.TargetID)
			if err != nil {
				return nil, err
			}
			if dst.Target != d.Target || dst.Policy != d.Policy {
				return nil, access.ErrConflict
			}
			actual, _, err := s.destination(ctx, tx, a, d.Target.DeployConfig)
			if err != nil {
				return nil, err
			}
			if actual != dst {
				return nil, access.ErrConflict
			}
			d.Before = d.After
			if err = baseline(ctx, tx, d); err != nil {
				return nil, err
			}
		}
		gates = append(gates, handoverGate{Resource: targetResource(d.Target), Graph: api.GraphRef{ID: w.DeployGraphID, Version: w.DeployVersion}})
	}
	for _, gate := range gates {
		var owner, space string
		err := tx.QueryRowContext(ctx, "SELECT space_id,migration_id FROM delivery_handover WHERE resource=?", gate.Resource).Scan(&space, &owner)
		if c.Action == "freeze_old" && errors.Is(err, sql.ErrNoRows) {
			continue
		}
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
		if c.Action == "freeze_old" || space != a.Space || owner != j.ID {
			return nil, access.ErrConflict
		}
	}
	return gates, nil
}

func changeGates(ctx context.Context, tx *sql.Tx, space string, j api.JobMigration, gates []handoverGate) error {
	switch j.State {
	case "isolated":
		for _, gate := range gates {
			if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_handover(resource,space_id,project_id,migration_id,graph_id,version,enabled) VALUES(?,?,?,?,?,?,0)", gate.Resource, space, j.ProjectID, j.ID, gate.Graph.ID, gate.Graph.Version); err != nil {
				return err
			}
		}
		return nil
	case "finished":
		_, err := tx.ExecContext(ctx, "DELETE FROM delivery_handover WHERE space_id=? AND project_id=? AND migration_id=?", space, j.ProjectID, j.ID)
		return err
	case "active", "withdrawing", "restored":
		result, err := tx.ExecContext(ctx, "UPDATE delivery_handover SET enabled=? WHERE space_id=? AND project_id=? AND migration_id=?", j.State == "active", space, j.ProjectID, j.ID)
		if err != nil {
			return err
		}
		if n, err := result.RowsAffected(); err != nil || n < 1 {
			return access.ErrConflict
		}
	}
	return nil
}

func pendingBuilds(ctx context.Context, tx *sql.Tx, space, project, graph string) error {
	rows, err := tx.QueryContext(ctx, "SELECT result FROM delivery_builds WHERE space_id=? AND project_id=? AND status='review'", space, project)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var raw []byte
		var v api.BuildResult
		if err := rows.Scan(&raw); err != nil {
			return err
		}
		if json.Unmarshal(raw, &v) != nil || v.GraphID == graph {
			return access.ErrConflict
		}
	}
	return rows.Err()
}
