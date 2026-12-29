package app

import (
	"context"
	"database/sql"
	"errors"
	"slices"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/modules/delivery/runner"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/remote/preflight"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func (s *Service) currentDispatch(ctx context.Context, tx *sql.Tx, j work.Job, id string) (deployment, error) {
	if err := s.Bus.CheckLease(ctx, tx, j); err != nil {
		return deployment{}, err
	}
	d, err := loadDispatch(ctx, tx, j.Space, id)
	if err != nil {
		return deployment{}, err
	}
	if d.JobID != j.ID || d.Actor.Member != j.Subject || d.Actor.Principal != j.Actor {
		return deployment{}, work.ErrLease
	}
	if d.Status == "running" || d.Status == "review" {
		err = owned(ctx, tx, d)
	}
	return d, err
}
func (s *Service) routeGuard(ctx context.Context, tx *sql.Tx, d deployment, t *contract.Task) (original, error) {
	if t != nil {
		if d.RunID != t.Run.ID || d.ID != t.Job.ID || !slices.Equal(graphVariables(t.Ports, t.Environment), d.Pins) {
			return original{}, work.ErrLease
		}
		if err := s.Graph.GuardTask(ctx, tx, *t); err != nil {
			return original{}, err
		}
		if err := s.Graph.GuardArtifact(ctx, tx, *t, d.Artifact.ID); err != nil {
			return original{}, err
		}
		if t.RetryOf != nil || t.Run.Source == "DEPLOY_RETRY" {
			before, err := s.retryEvidence(ctx, tx, *t, d)
			if err != nil {
				return original{}, err
			}
			if before.After != d.Before {
				return original{}, access.ErrConflict
			}
			if err = gateAllows(ctx, tx, graphResource(t.Actor.Space, t.Run.GraphID), t.Actor.Space, d.Input.ProjectID, d.Graph); err != nil {
				return original{}, err
			}
			if err = gateAllows(ctx, tx, targetResource(d.Target), t.Actor.Space, d.Input.ProjectID, d.Graph); err != nil {
				return original{}, err
			}
		}
	}
	if s.Bus.Now().UnixMilli() >= d.ExpiresAt {
		return original{}, access.ErrDenied
	} else if d.Target.Stage == "production" {
		// Production writes must originate in this exact graph job. Recheck
		// the production permission and the pinned machine on every phase.
		if t == nil || d.Permission != "delivery.execute" || d.Policy.Probe == "" {
			return original{}, access.ErrDenied
		}
	} else if d.Target.Stage != "test" || d.Permission != "delivery.deploy" {
		return original{}, access.ErrDenied
	}
	if err := baseline(ctx, tx, d); err != nil {
		return original{}, err
	}
	return s.validatePlan(ctx, tx, d)
}

// beginPhase is committed before SSH. Only queued and staged have no
// unconfirmed remote write and may safely advance after a worker restart.
func (s *Service) beginPhase(ctx context.Context, tx *sql.Tx, j work.Job, id string, t *contract.Task) (deployment, original, bool, error) {
	d, err := s.currentDispatch(ctx, tx, j, id)
	var content original
	if err != nil || d.Status != "running" {
		return d, content, false, err
	}
	if d.Phase != "queued" && d.Phase != "staged" {
		d.Status, d.Reason = "review", "lost_receipt"
		err = s.journal(ctx, tx, &d, d.Actor)
		return d, content, false, err
	}
	v, err := s.routeGuard(ctx, tx, d, t)
	if err != nil {
		d.Status, d.Phase, d.Reason = "failed", "blocked", "stale_or_denied"
		err = s.journal(ctx, tx, &d, d.Actor)
		return d, content, false, err
	}
	if d.Phase == "queued" {
		d.Phase = "sending"
		content = v
	} else {
		d.Phase = "switching"
	}
	err = s.journal(ctx, tx, &d, d.Actor)
	return d, content, true, err
}

func acceptReceipt(d *deployment, r runner.Receipt, err error) {
	d.Status, d.Reason = "review", "lost_receipt"
	if err != nil {
		// A fresh connection can also fail while reconciling an older
		// attempt. Keep the fence until the host has confirmed its state.
		if code := preflight.Code(err); code != "" {
			d.Reason = code
		}
		return
	}
	if d.Phase == "sending" && (r.State == "aborted" && r.Actual == d.Before || r.State == "unknown") {
		switch r.Reason {
		case "target_full", "target_io", "incomplete", "invalid_content", "source_corrupt":
			d.Reason = r.Reason
			if r.State == "aborted" {
				d.Status, d.Phase, d.After = "failed", "aborted", r.Actual
			}
			return
		}
	}
	d.After = r.Actual
	if r.State == "aborted" && r.Actual == d.Before {
		d.Status, d.Phase, d.Reason = "failed", "aborted", "not_active"
		return
	}
	if !d.Restored && d.Phase == "sending" && r.State == "staged" && r.Actual == d.Before {
		d.Status, d.Phase, d.Reason = "running", "staged", ""
		return
	}
	// A historical phase can precede the actual switch. Only an exact match
	// of the host's slot, platform and artifact can attest it during review.
	if (d.Phase == "switching" || d.Restored) && r.Actual == domain.Expected(d.ID, d.Artifact) {
		switch r.State {
		case "healthy":
			d.Status, d.Phase, d.Reason, d.Healthy = "success", "confirmed", "", true
			return
		case "unhealthy", "unchecked":
			d.Status, d.Phase, d.Reason = "failed", "confirmed", "health_failed"
			return
		}
	}
	d.Reason = "drift_or_mismatch"
}

func (s *Service) progressDeploy(ctx context.Context, j work.Job, id string, t *contract.Task) (api.Deployment, error) {
	for {
		var d deployment
		var content original
		var send bool
		err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
			var err error
			d, content, send, err = s.beginPhase(ctx, tx, j, id, t)
			return err
		})
		if err != nil || !send {
			return d.Deployment, err
		}
		guard := func(ctx context.Context, tx *sql.Tx) error {
			live, err := s.currentDispatch(ctx, tx, j, id)
			if err != nil {
				return err
			}
			if live.Phase != d.Phase || live.Status != "running" {
				return work.ErrLease
			}
			_, err = s.routeGuard(ctx, tx, d, t)
			return err
		}
		action := "stage"
		if d.Phase == "switching" {
			action = "activate"
		}
		var reply runner.Receipt
		var callErr error
		if action == "stage" && content.check(ctx, s, d.Actor.Space, nil) != nil {
			reply = runner.Receipt{State: "aborted", Reason: "source_corrupt", Actual: d.Before}
		} else {
			reply, callErr = s.exchange(ctx, d, action, content, guard)
		}
		err = s.Bus.RecordResult(ctx, j, func(ctx context.Context, tx *sql.Tx, stopped bool) error {
			if stopped {
				// A stop between SSH and the local result may only settle the
				// original phase. A staged artifact cannot proceed to activation.
				live, err := loadDispatch(ctx, tx, j.Space, id)
				if err != nil {
					return err
				}
				if live.JobID != j.ID || live.Actor.Member != j.Subject || live.Actor.Principal != j.Actor ||
					live.Phase != d.Phase || live.Status != "review" || live.Reason != "space_paused" {
					return work.ErrLease
				}
				acceptReceipt(&d, reply, callErr)
				if d.Status == "running" {
					d.Status, d.Phase, d.Reason = "failed", "blocked", "space_paused"
				}
				return s.journal(ctx, tx, &d, d.Actor)
			}
			live, err := s.currentDispatch(ctx, tx, j, id)
			if err != nil {
				return err
			}
			if live.Phase != d.Phase || live.Status != "running" {
				return work.ErrLease
			}
			if _, err := s.routeGuard(ctx, tx, d, t); err != nil {
				d.Status, d.Reason = "review", "postcheck_failed"
			} else {
				acceptReceipt(&d, reply, callErr)
			}
			if action == "stage" {
				if err := s.recordCheck(ctx, tx, d.Actor, d.Artifact.ID, "send", d.Phase == "staged"); err != nil {
					return err
				}
			}
			if d.Phase == "confirmed" {
				if err := s.recordCheck(ctx, tx, d.Actor, d.Artifact.ID, "deployed", true); err != nil {
					return err
				}
			}
			return s.journal(ctx, tx, &d, d.Actor)
		})
		if err != nil || d.Status != "running" {
			return d.Deployment, err
		}
	}
}

func (s *Service) deployJob(ctx context.Context, j work.Job) (work.Command, error) {
	_, err := s.progressDeploy(ctx, j, j.Target, nil)
	return nil, err
}

func (s *Service) graphPlan(ctx context.Context, tx *sql.Tx, t contract.Task) (deployment, error) {
	id, rev, ok := domain.Version(argument(t, "target"))
	if !ok {
		return deployment{}, access.ErrDenied
	}
	dst, err := loadDestination(ctx, tx, t.Actor.Space, id)
	if err != nil {
		return deployment{}, err
	}
	if s.Graph == nil {
		return deployment{}, access.ErrDenied
	}
	if err := s.Graph.CheckProjectScope(ctx, tx, t.Actor.Space, t.Run.GraphID, dst.Target.ProjectID); err != nil {
		return deployment{}, err
	}
	artifact := argument(t, "artifact")
	if err := s.Graph.GuardArtifact(ctx, tx, t, artifact); err != nil {
		return deployment{}, err
	}
	point := "delivery.deploy"
	if dst.Policy.Stage == "production" {
		point = "delivery.execute"
	}
	d, _, err := s.resolvePlan(ctx, tx, t.Actor, api.DeployInput{ProjectID: dst.Target.ProjectID, TargetID: id, Revision: rev, ArtifactID: artifact}, point, graphVariables(t.Ports, t.Environment)...)
	if err != nil {
		return deployment{}, err
	}
	d.Graph = api.GraphRef{ID: t.Run.GraphID, Version: t.Run.Version}
	if err = gateAllows(ctx, tx, graphResource(t.Actor.Space, t.Run.GraphID), t.Actor.Space, d.Input.ProjectID, d.Graph); err != nil {
		return deployment{}, err
	}
	if err = gateAllows(ctx, tx, targetResource(d.Target), t.Actor.Space, d.Input.ProjectID, d.Graph); err != nil {
		return deployment{}, err
	}
	if t.Run.Source == "UPSTREAM" && d.Artifact.RunID != t.Run.Parent {
		return deployment{}, access.ErrDenied
	}
	return d, nil
}

func (s *Service) AuthorizeDeploy(ctx context.Context, tx *sql.Tx, t contract.Task) error {
	d, err := s.graphPlan(ctx, tx, t)
	if err == nil && (t.RetryOf != nil || t.Run.Source == "DEPLOY_RETRY") {
		_, err = s.retryEvidence(ctx, tx, t, d)
	}
	if errors.Is(err, access.ErrInvalid) {
		return access.ErrDenied
	}
	return err
}

func (s *Service) RunDeploy(ctx context.Context, t contract.Task) (api.Deployment, error) {
	var d deployment
	failed := api.Deployment{Status: "failed"}
	if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		var err error
		d, err = s.graphPlan(ctx, tx, t)
		if err == nil && (t.RetryOf != nil || t.Run.Source == "DEPLOY_RETRY") {
			_, err = s.retryEvidence(ctx, tx, t, d)
		}
		return err
	}); err != nil {
		return failed, nil
	}
	if err := s.observeBaseline(ctx, &d, &t); err != nil {
		return failed, nil
	}
	d.ID, d.JobID, d.RunID = t.Job.ID, t.Job.ID, t.Run.ID
	if err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		if _, err := s.routeGuard(ctx, tx, d, &t); err != nil {
			return err
		}
		return s.reserve(ctx, tx, &d)
	}); err != nil {
		return failed, nil
	}
	return s.progressDeploy(ctx, t.Job, d.ID, &t)
}
func (s *Service) LookupDeploy(ctx context.Context, t contract.Task) (api.Deployment, error) {
	var out api.Deployment
	err := s.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
		d, err := s.currentDispatch(ctx, tx, t.Job, t.Job.ID)
		if errors.Is(err, access.ErrConflict) {
			out.Status = "failed"
			return nil
		}
		if err != nil {
			return err
		}
		if d.Status == "running" {
			d.Status, d.Reason = "review", "lost_receipt"
			if err = s.journal(ctx, tx, &d, d.Actor); err != nil {
				return err
			}
		}
		out = d.Deployment
		return nil
	})
	return out, err
}
