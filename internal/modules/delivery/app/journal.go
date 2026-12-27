package app

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func free(ctx context.Context, tx *sql.Tx, d deployment) error {
	var busy bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_mutex WHERE physical=?)", domain.Physical(d.Target)).Scan(&busy); err != nil {
		return err
	}
	if busy {
		return access.ErrConflict
	}
	return nil
}
func owned(ctx context.Context, tx *sql.Tx, d deployment) error {
	var ok bool
	if err := tx.QueryRowContext(ctx, "SELECT EXISTS(SELECT 1 FROM delivery_mutex WHERE physical=? AND space_id=? AND deployment=?)", domain.Physical(d.Target), d.Actor.Space, d.ID).Scan(&ok); err != nil {
		return err
	}
	if !ok {
		return work.ErrLease
	}
	return nil
}
func (s *Service) reserve(ctx context.Context, tx *sql.Tx, d *deployment) error {
	if d.Target.Stage == "test" {
		if err := gateAllows(ctx, tx, targetResource(d.Target), d.Actor.Space, d.Input.ProjectID, d.Graph); err != nil {
			return err
		}
	}
	if err := baseline(ctx, tx, *d); err != nil {
		return err
	}
	if err := free(ctx, tx, *d); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_mutex(physical,space_id,deployment) VALUES(?,?,?)", domain.Physical(d.Target), d.Actor.Space, d.ID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_holds(space_id,artifact_id,consumer) VALUES(?,?,?)", d.Actor.Space, d.Artifact.ID, d.ID); err != nil {
		return err
	}
	d.Phase, d.Status = "queued", "running"
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO delivery_deployments(space_id,project_id,id,job,created_at,phase,status,snapshot) VALUES(?,?,?,?,?,?,?,?)", d.Actor.Space, d.Input.ProjectID, d.ID, d.JobID, d.CreatedAt, d.Phase, d.Status, raw)
	if err != nil {
		return err
	}
	return s.Audit(ctx, tx, d.Actor, "delivery.reserve", d.ID)
}
func loadDispatch(ctx context.Context, tx *sql.Tx, space, id string) (deployment, error) {
	var d deployment
	var raw []byte
	err := tx.QueryRowContext(ctx, "SELECT snapshot FROM delivery_deployments WHERE space_id=? AND id=?", space, id).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return d, access.ErrConflict
	}
	if err != nil {
		return d, err
	}
	if json.Unmarshal(raw, &d) != nil || d.ID != id || d.Actor.Space != space {
		return deployment{}, access.ErrConflict
	}
	return d, nil
}

func (s *Service) journal(ctx context.Context, tx *sql.Tx, d *deployment, actor access.Subject) error {
	if err := owned(ctx, tx, *d); err != nil {
		return err
	}
	if d.Status != "review" && d.Status != "running" {
		d.FinishedAt = s.Bus.Now().UnixMilli()
		if d.ReleaseID != "" && d.Status == "success" && d.Healthy {
			if _, err := tx.ExecContext(ctx, "INSERT INTO delivery_verified(physical,space_id,project_id,release_id,slot,artifact_id,digest) VALUES(?,?,?,?,?,?,?)", domain.Physical(d.Target), d.Actor.Space, d.Input.ProjectID, d.ReleaseID, d.ID, d.Artifact.ID, d.Artifact.Digest); err != nil {
				return err
			}
		}
		if d.After.Slot == d.ID {
			if d.After != domain.Expected(d.ID, d.Artifact) {
				return access.ErrConflict
			}
			raw, err := json.Marshal(d.After)
			if err != nil {
				return err
			}
			_, err = tx.ExecContext(ctx, "INSERT INTO delivery_live(physical,baseline) VALUES(?,?) ON CONFLICT(physical) DO UPDATE SET baseline=excluded.baseline", domain.Physical(d.Target), raw)
			if err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM delivery_mutex WHERE physical=? AND space_id=? AND deployment=?", domain.Physical(d.Target), d.Actor.Space, d.ID); err != nil {
			return err
		}
	}
	raw, err := json.Marshal(d)
	if err != nil {
		return err
	}
	r, err := tx.ExecContext(ctx, "UPDATE delivery_deployments SET phase=?,status=?,snapshot=? WHERE space_id=? AND id=? AND job=? AND status IN ('running','review')", d.Phase, d.Status, raw, d.Actor.Space, d.ID, d.JobID)
	if err != nil {
		return err
	}
	if n, err := r.RowsAffected(); err != nil || n != 1 {
		return work.ErrLease
	}
	if d.ReleaseID != "" && d.Status != "running" {
		if err := s.event(ctx, tx, actor, d.ReleaseID, "target", d.ID+" "+d.Status+" "+d.Phase+" "+d.Reason); err != nil {
			return err
		}
	}
	return s.Audit(ctx, tx, actor, "delivery."+d.Phase, d.ID+"."+d.Status)
}

func (s *Service) Deployments(ctx context.Context, in api.DeploymentQuery) (api.DeploymentPage, error) {
	out := api.DeploymentPage{Items: []api.Deployment{}}
	err := s.Run(ctx, "delivery.history", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if in.Offset < 0 {
			return access.ErrInvalid
		}
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		rows, err := tx.QueryContext(ctx, "SELECT snapshot FROM delivery_deployments WHERE space_id=? AND project_id=? ORDER BY created_at DESC,id LIMIT 51 OFFSET ?", a.Space, in.ProjectID, in.Offset)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			if len(out.Items) >= 50 {
				out.More = true
				break
			}
			var raw []byte
			var d deployment
			if err := rows.Scan(&raw); err != nil {
				return err
			}
			if json.Unmarshal(raw, &d) != nil || d.Input.ProjectID != in.ProjectID {
				return access.ErrConflict
			}
			if s.Use != nil && s.Use(ctx, tx, a, d.Target.Machine) == nil {
				out.Items = append(out.Items, d.Deployment)
			}
		}
		return rows.Err()
	})
	if err != nil {
		return api.DeploymentPage{}, err
	}
	return out, nil
}
func (s *Service) InspectDeployment(ctx context.Context, in api.DeployRef) (api.Deployment, error) {
	var out api.Deployment
	err := s.Run(ctx, "delivery.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
			return err
		}
		d, err := loadDispatch(ctx, tx, a.Space, in.ID)
		if err != nil {
			return err
		}
		if d.Input.ProjectID != in.ProjectID || s.Use == nil || s.Use(ctx, tx, a, d.Target.Machine) != nil {
			return access.ErrDenied
		}
		out = d.Deployment
		if d.Status == "review" || d.Status == "running" {
			// Only offer reconciliation once the job has exited and the current
			// operator can still reach the exact host and physical service.
			info, err := s.inspection(ctx, tx, a, in)
			if err == nil {
				out.Reconcile = &api.ReconcileInfo{Member: a.Member, User: info.Machine.Binding.User, CredentialVersion: info.Machine.Binding.Version}
			} else if !errors.Is(err, access.ErrDenied) && !errors.Is(err, access.ErrConflict) && !errors.Is(err, work.ErrLease) {
				return err
			}
		}
		return nil
	})
	if err != nil {
		return api.Deployment{}, err
	}
	return out, nil
}
