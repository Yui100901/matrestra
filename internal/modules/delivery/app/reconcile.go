package app

import (
	"context"
	"database/sql"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type inspection struct {
	Dispatch deployment
	Actor    access.Subject
	Machine  remote.Target
}

func (s *Service) inspection(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.DeployRef) (inspection, error) {
	var out inspection
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.reconcile"); err != nil {
		return out, err
	}
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
		return out, err
	}
	d, err := loadDispatch(ctx, tx, a.Space, ref.ID)
	if err != nil {
		return out, err
	}
	if d.Input.ProjectID != ref.ProjectID || (d.Status != "review" && d.Status != "running") {
		return out, access.ErrConflict
	}
	active, err := s.Bus.ActiveJob(ctx, tx, a.Space, d.JobID)
	if err != nil {
		return out, err
	}
	if active {
		return out, access.ErrConflict
	}
	if err := owned(ctx, tx, d); err != nil {
		return out, err
	}
	dst, t, err := s.destination(ctx, tx, a, d.Target.DeployConfig)
	if err != nil {
		return out, err
	}
	if dst.Policy != d.Policy || dst.Target.Fingerprint != d.Target.Fingerprint || dst.Target.Path != d.Target.Path {
		return out, access.ErrConflict
	}
	return inspection{Dispatch: d, Actor: a, Machine: t}, nil
}

func (s *Service) ReviewReconcile(ctx context.Context, in api.DeployReview) (api.Ticket, error) {
	return s.Acknowledge(ctx, "delivery.reconcile", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) (any, error) {
		return s.inspection(ctx, tx, a, in.Ref)
	})
}

// Reconcile can fence an abandoned slot or attest a completed switch. Its
// remote action never activates a version or reruns the health check.
func (s *Service) Reconcile(ctx context.Context, in api.DeployApply) (api.Deployment, error) {
	var record inspection
	err := s.Run(ctx, "delivery.reconcile", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		record, err = s.inspection(ctx, tx, a, in.Ref)
		if err != nil {
			return err
		}
		if err = s.ConsumeImpact(ctx, tx, in.Token, "delivery.reconcile", record); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.reconcile", in.Ref.ID)
	})
	if err != nil {
		return api.Deployment{}, err
	}
	check := func(ctx context.Context, tx *sql.Tx) error {
		live, err := s.inspection(ctx, tx, record.Actor, in.Ref)
		if err != nil {
			return err
		}
		if live.Machine != record.Machine || live.Dispatch.Phase != record.Dispatch.Phase {
			return access.ErrConflict
		}
		return nil
	}
	req := record.Dispatch
	req.Actor, req.Machine = record.Actor, record.Machine
	call, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	reply, remoteErr := s.exchange(call, req, "reconcile", domain.Content{}, check)
	d := record.Dispatch
	err = s.Run(ctx, "delivery.reconciled", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != record.Actor {
			return access.ErrDenied
		}
		if err := check(ctx, tx); err != nil {
			return err
		}
		acceptReceipt(&d, reply, remoteErr)
		if d.Phase == "confirmed" {
			if _, err := s.readOriginal(ctx, tx, a.Space, api.ArtifactRef{ProjectID: in.Ref.ProjectID, ID: d.Artifact.ID}); err != nil {
				return err
			}
			if err := s.recordCheck(ctx, tx, a, d.Artifact.ID, "reconciled", true); err != nil {
				return err
			}
		}
		return s.journal(ctx, tx, &d, a)
	})
	if err != nil {
		return api.Deployment{}, err
	}
	return d.Deployment, nil
}
