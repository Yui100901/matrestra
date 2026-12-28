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

func (s *Service) attemptLink(ctx context.Context, tx *sql.Tx, a access.Subject, project string, item api.DeliveryActivity, run string) *api.DeliveryRun {
	if run == "" || s.Graph == nil || item.Status != "failed" && item.Status != "timeout" && item.Status != "review" {
		return nil
	}
	ref, err := s.Graph.LinkedAttempt(ctx, tx, a, project, run, item.ID)
	if err != nil {
		return nil
	}
	return &api.DeliveryRun{GraphID: ref.ID, RunID: run, Version: ref.Version}
}

func (s *Service) deploymentActivity(ctx context.Context, tx *sql.Tx, a access.Subject, d deployment) api.DeliveryActivity {
	v := api.DeliveryActivity{ID: d.ID, Status: d.Status, At: d.CreatedAt, Name: d.Target.Name}
	v.Run = s.attemptLink(ctx, tx, a, d.Input.ProjectID, v, d.RunID)
	return v
}

// delivery_live is a cross-space physical guard, never an authorization
// source. Only an activation belonging to this very target can be displayed.
func (s *Service) activeRelease(ctx context.Context, tx *sql.Tx, a access.Subject, t api.DeployTarget) (*api.ActivatedRelease, error) {
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT baseline FROM delivery_live WHERE physical=?", domain.Physical(t)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var slot api.DeployBaseline
	if json.Unmarshal(raw, &slot) != nil {
		return nil, access.ErrConflict
	}
	d := deployment{Actor: a}
	d.Target = t
	current, err := s.knownVersion(ctx, tx, d, slot)
	if err != nil || current == nil {
		return nil, err
	}
	health := "unknown"
	switch {
	case !current.Target.Probe:
		health = "unchecked"
	case current.Healthy:
		health = "passed"
	case current.Reason == "health_failed":
		health = "failed"
	}
	return &api.ActivatedRelease{ID: current.ID, ArtifactID: current.Artifact.ID, At: current.FinishedAt, Health: health}, nil
}

// Both callers resolve current machine grants first. Only the inverse
// server view needs an older failure when the latest attempt succeeded.
func (s *Service) serviceReleases(ctx context.Context, tx *sql.Tx, a access.Subject, in api.DeployTargetsQuery, visible []api.DeployTarget) ([]api.ServiceRelease, error) {
	return s.releaseActivity(ctx, tx, a, in, visible, nil)
}

func (s *Service) releaseActivity(ctx context.Context, tx *sql.Tx, a access.Subject, in api.DeployTargetsQuery, visible []api.DeployTarget, failures map[string]*api.DeliveryActivity) ([]api.ServiceRelease, error) {
	var out []api.ServiceRelease
	type slot struct {
		index  int
		target api.DeployTarget
	}
	pending := map[string]slot{}
	for _, target := range visible {
		if target.ProjectID != in.ID || in.Environment != "" && target.Machine.Environment != in.Environment {
			continue
		}
		active, err := s.activeRelease(ctx, tx, a, target)
		if err != nil {
			return nil, err
		}
		pending[target.ID] = slot{len(out), target}
		out = append(out, api.ServiceRelease{TargetID: target.ID, Revision: target.Revision, Active: active})
	}
	if len(pending) == 0 {
		return out, nil
	}

	// The newest attempt may have failed before activation. Preserve the
	// confirmed release independently, including a failed health check.
	rows, err := tx.QueryContext(ctx, `SELECT id,json_extract(CAST(snapshot AS TEXT),'$.input.targetId'),status
 FROM delivery_deployments WHERE space_id=? AND project_id=? ORDER BY created_at DESC,rowid DESC`, a.Space, in.ID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for len(pending) > 0 && rows.Next() {
		var id, targetID, status string
		if err := rows.Scan(&id, &targetID, &status); err != nil {
			return nil, err
		}
		p, ok := pending[targetID]
		if !ok || out[p.index].Latest != nil && status != "failed" && status != "timeout" {
			continue
		}
		d, err := loadDispatch(ctx, tx, a.Space, id)
		if err != nil {
			return nil, err
		}
		target := p.target
		if d.Input.ProjectID != in.ID || d.Target.ProjectID != in.ID || d.Target.ID != target.ID ||
			d.Target.Service != target.Service || d.Target.Machine != target.Machine || domain.Physical(d.Target) != domain.Physical(target) {
			continue
		}
		item := s.deploymentActivity(ctx, tx, a, d)
		if out[p.index].Latest == nil {
			out[p.index].Latest = &item
		}
		if failures != nil {
			if item.Status != "failed" && item.Status != "timeout" {
				continue
			}
			if out[p.index].Latest.ID != item.ID {
				failures[targetID] = &item
			}
		}
		delete(pending, targetID)
	}
	return out, rows.Err()
}
