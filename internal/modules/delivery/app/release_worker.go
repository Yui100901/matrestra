package app

import (
	"context"
	"database/sql"
	"reflect"

	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) guardRelease(ctx context.Context, tx *sql.Tx, d deployment) error {
	if d.Target.Stage != "production" || d.Permission != "delivery.request" || d.JobID == "" || d.RunID != "" {
		return access.ErrDenied
	}
	r, err := readRelease(ctx, tx, d.Actor.Space, d.ReleaseID)
	if err != nil {
		return err
	}
	if r.State != "running" || d.JobID != r.JobID || r.Executor != d.Actor.Member || r.Requester != d.Actor {
		return access.ErrDenied
	}
	if err = s.people(ctx, tx, r, true); err != nil {
		return err
	}
	if err = confirmDecision(ctx, tx, r); err != nil {
		return err
	}
	for _, step := range r.Steps {
		if step.ID == d.ID {
			if !samePlan(step, d) || step.JobID != d.JobID {
				return access.ErrDenied
			}
			return historical(ctx, tx, r, d)
		}
	}
	return access.ErrDenied
}

func samePlan(a, b deployment) bool {
	return reflect.DeepEqual(a.DeployPlan, b.DeployPlan) && a.Actor == b.Actor && a.Machine == b.Machine && a.Policy == b.Policy && a.Variables == b.Variables && a.ProjectRevision == b.ProjectRevision && a.Permission == b.Permission && a.ReleaseID == b.ReleaseID
}

func releaseForJob(ctx context.Context, tx *sql.Tx, j work.Job) (release, error) {
	r, err := readRelease(ctx, tx, j.Space, j.Target)
	if err != nil {
		return r, err
	}
	if j.Module != "delivery" || j.Kind != "release" || j.Cause != r.ID || r.JobID != j.ID || r.Requester.Member != j.Subject || r.Requester.Principal != j.Actor {
		return release{}, work.ErrLease
	}
	return r, nil
}

// One target per batch. A restarted job only advances past a durably
// confirmed, healthy predecessor. A missing receipt keeps that target locked.
func (s *Service) releaseJob(ctx context.Context, j work.Job) (work.Command, error) {
	var r release
	err := s.Bus.Admit(ctx, j, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		r, err = releaseForJob(ctx, tx, j)
		return err
	})
	if err != nil || r.State != "running" {
		return nil, err
	}
	for _, step := range r.Steps {
		d, err := s.progressDeploy(ctx, j, step.ID, nil)
		if err != nil {
			return nil, err
		}
		if d.Status != "success" || !d.Healthy {
			break
		}
	}
	// Finalize and release untouched reservations in the job's fenced commit.
	return func(ctx context.Context, tx *sql.Tx) error {
		live, err := releaseForJob(ctx, tx, j)
		if err != nil {
			return err
		}
		if live.State != "running" || live.Revision != r.Revision {
			return work.ErrLease
		}
		live.State = "success"
		for _, step := range live.Steps {
			d, err := loadDispatch(ctx, tx, j.Space, step.ID)
			if err != nil {
				return err
			}
			if d.ReleaseID != r.ID || d.JobID != j.ID {
				return work.ErrLease
			}
			if d.Status == "running" {
				if live.State != "paused" || d.Phase != "queued" {
					return work.ErrLease
				}
				d.Status, d.Phase, d.Reason = "failed", "skipped", "previous_batch_failed"
				if err = s.journal(ctx, tx, &d, r.Requester); err != nil {
					return err
				}
			}
			if d.Status != "success" || !d.Healthy {
				live.State = "paused"
			}
		}
		live.FinishedAt = s.Bus.Now().UnixMilli()
		if err = storeRelease(ctx, tx, &live); err != nil {
			return err
		}
		return s.event(ctx, tx, r.Requester, r.ID, live.State, j.ID)
	}, nil
}
