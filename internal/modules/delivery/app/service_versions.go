package app

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/delivery/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

type versionScope struct {
	target   destination
	expected api.DeployBaseline
}

// delivery_live is keyed by physical path, not by space. Use it to guard
// concurrent changes, never as authority to disclose a different deployment.
func (s *Service) versionScope(ctx context.Context, tx *sql.Tx, a access.Subject, in api.ServiceVersionTarget) (versionScope, deployment, error) {
	var scope versionScope
	var d deployment
	if in.ProjectID == "" || in.TargetID == "" || in.Revision < 1 {
		return scope, d, access.ErrInvalid
	}
	if _, err := s.authorize(ctx, tx, a, in.ProjectID, "delivery.artifacts"); err != nil {
		return scope, d, err
	}
	dst, err := loadDestination(ctx, tx, a.Space, in.TargetID)
	if err != nil {
		return scope, d, err
	}
	if dst.Target.ProjectID != in.ProjectID || dst.Target.Revision != in.Revision {
		return scope, d, access.ErrConflict
	}
	point := "delivery.deploy"
	if dst.Policy.Stage == "production" {
		point = "delivery.execute"
	} else if dst.Policy.Stage != "test" {
		return scope, d, access.ErrDenied
	}
	if _, err := s.authorize(ctx, tx, a, in.ProjectID, point); err != nil {
		return scope, d, err
	}
	live, machine, err := s.destination(ctx, tx, a, dst.Target.DeployConfig)
	if err != nil {
		return scope, d, err
	}
	if live != dst {
		return scope, d, access.ErrConflict
	}
	scope.target = dst
	d.Actor, d.Target, d.Machine, d.Policy = a, dst.Target, machine, dst.Policy
	if err := free(ctx, tx, d); err != nil {
		return scope, d, err
	}
	var raw []byte
	err = tx.QueryRowContext(ctx, "SELECT baseline FROM delivery_live WHERE physical=?", domain.Physical(dst.Target)).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return scope, d, nil
	}
	if err != nil {
		return scope, d, err
	}
	if json.Unmarshal(raw, &scope.expected) != nil || scope.expected.Slot == "" {
		return scope, d, access.ErrConflict
	}
	return scope, d, nil
}

// Only disclose a release previously activated on this project target.
// The remote receipt is untrusted and must match a stamped artifact.
func (s *Service) knownVersion(ctx context.Context, tx *sql.Tx, d deployment, b api.DeployBaseline) (*deployment, error) {
	if b.Slot == "" {
		return nil, nil
	}
	record, err := loadDispatch(ctx, tx, d.Actor.Space, b.Slot)
	if errors.Is(err, access.ErrConflict) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if record.Input.ProjectID != d.Target.ProjectID || record.Input.TargetID != d.Target.ID ||
		record.Target.ID != d.Target.ID || record.Target.Machine != d.Target.Machine ||
		domain.Physical(record.Target) != domain.Physical(d.Target) || record.FinishedAt <= 0 || record.After != b || domain.Expected(record.ID, record.Artifact) != b {
		return nil, nil
	}
	return &record, nil
}

func (s *Service) ServiceVersionCheck(ctx context.Context, in api.ServiceVersionTarget) (api.ServiceVersionResult, error) {
	var out api.ServiceVersionResult
	var d deployment
	var before versionScope
	err := s.Run(ctx, "delivery.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		var err error
		before, d, err = s.versionScope(ctx, tx, a, in)
		return err
	})
	if err != nil {
		return out, err
	}
	d.ID = rand.Text()
	guard := func(ctx context.Context, tx *sql.Tx) error {
		now, current, err := s.versionScope(ctx, tx, d.Actor, in)
		if err != nil {
			return err
		}
		if now != before || current.Machine != d.Machine {
			return access.ErrConflict
		}
		return nil
	}
	reply, err := s.exchange(ctx, d, "inspect", original{}, guard)
	if err != nil {
		return out, err
	}
	if reply.State != "observed" || !domain.Platform(reply.Actual.Platform) {
		return out, access.ErrConflict
	}
	err = s.Run(ctx, "delivery.inspect", "", func(ctx context.Context, tx *sql.Tx, a access.Subject) error {
		if a != d.Actor {
			return access.ErrDenied
		}
		if err := guard(ctx, tx); err != nil {
			return err
		}
		out.CheckedAt = s.Bus.Now().UnixMilli()
		if err := s.compareVersion(ctx, tx, d, before.expected, &reply.Actual, &out); err != nil {
			return err
		}
		return s.Audit(ctx, tx, a, "delivery.inspect", in.TargetID)
	})
	if err != nil {
		return api.ServiceVersionResult{}, err
	}
	return out, nil
}

// Keep a failed live read distinct from a confirmed missing directory. Only
// disclose slots whose receipt and artifact both belong to this target.
func (s *Service) compareVersion(ctx context.Context, tx *sql.Tx, d deployment, baseline api.DeployBaseline, observation *api.DeployBaseline, out *api.ServiceVersionResult) error {
	expected, err := s.knownVersion(ctx, tx, d, baseline)
	if err != nil {
		return err
	}
	if expected != nil {
		out.Expected = &expected.After
		out.ArtifactID = expected.Artifact.ID
		out.Healthy = expected.Healthy
		out.DeployedAt = expected.FinishedAt
	}
	if observation == nil {
		return nil
	}
	actual, err := s.knownVersion(ctx, tx, d, *observation)
	if err != nil {
		return err
	}
	if actual != nil {
		out.Actual = &actual.After
	}
	out.Platform = observation.Platform
	switch {
	case out.Expected == nil && observation.Slot == "":
		out.State = "empty"
	case out.Expected == nil:
		out.State = "untracked"
	case observation.Slot == "":
		out.State = "missing"
	case *observation == baseline:
		out.State = "match"
	default:
		out.State = "different"
	}
	return nil
}
