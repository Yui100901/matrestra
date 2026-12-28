package app

import (
	"bytes"
	"context"
	"database/sql"
	"io"
	"reflect"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// TargetScope only locates a target's resources for an in-process permission
// check. It grants no access. A collector must still use VerifiedTarget.
func TargetScope(ctx context.Context, tx *sql.Tx, space, id string) (api.DeployConfig, error) {
	dst, err := loadDestination(ctx, tx, space, id)
	if err != nil {
		return api.DeployConfig{}, access.ErrDenied
	}
	v := dst.Target
	return api.DeployConfig{ID: v.ID, Revision: v.Revision, ProjectID: v.ProjectID, Service: v.Service, Machine: api.ProjectUse{Target: v.Machine.Target}}, nil
}

// VerifiedTarget is for trusted host adapters. Resolve an existing target
// under the same handover, project, SSH identity and credential gates as a
// file deployment. The consumer must also enforce its own stage policy.
func (s *Service) VerifiedTarget(ctx context.Context, tx *sql.Tx, a access.Subject, project, id string, revision int64, g api.GraphRef) (api.DeployTarget, remote.Target, error) {
	dst, err := loadDestination(ctx, tx, a.Space, id)
	v := dst.Target
	if err != nil || v.ProjectID != project || v.Revision != revision {
		return api.DeployTarget{}, remote.Target{}, access.ErrConflict
	}
	if _, err = s.authorize(ctx, tx, a, v.ProjectID, "delivery.artifacts"); err != nil {
		return api.DeployTarget{}, remote.Target{}, err
	}
	live, machine, err := s.destination(ctx, tx, a, v.DeployConfig)
	if err != nil {
		return api.DeployTarget{}, remote.Target{}, err
	}
	if live != dst {
		return api.DeployTarget{}, remote.Target{}, access.ErrConflict
	}
	if g.ID != "" {
		if err = gateAllows(ctx, tx, graphResource(a.Space, g.ID), a.Space, v.ProjectID, g); err != nil {
			return api.DeployTarget{}, remote.Target{}, err
		}
	}
	if err = gateAllows(ctx, tx, targetResource(v), a.Space, v.ProjectID, g); err != nil {
		return api.DeployTarget{}, remote.Target{}, err
	}
	return v, machine, nil
}

// CheckServiceStart validates a manual service-card handoff before earlier
// steps on the same path can start. Deployment still checks at execution.
func (s *Service) CheckServiceStart(ctx context.Context, tx *sql.Tx, a access.Subject, g api.GraphRef, v api.GraphServiceStart) error {
	target, _, err := s.VerifiedTarget(ctx, tx, a, v.ProjectID, v.TargetID, v.Revision, g)
	if err != nil {
		return err
	}
	point := "delivery.deploy"
	if target.Stage == "production" && target.Probe {
		point = "delivery.execute"
	} else if target.Stage != "test" {
		return access.ErrDenied
	}
	_, err = s.authorize(ctx, tx, a, v.ProjectID, point)
	return err
}

// VerifiedExecutable defers IO until after the authorization transaction.
// to an authorized in-process consumer. No workspace path or script escapes.
func (s *Service) VerifiedExecutable(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (api.Artifact, func(context.Context, io.Writer) error, error) {
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
		return api.Artifact{}, nil, err
	}
	v, err := s.readOriginal(ctx, tx, a.Space, ref)
	if err != nil || v.Meta.Product.Kind != "file" || !v.Meta.Executable || v.Meta.Entries != 1 || v.Meta.Bytes <= 0 {
		return api.Artifact{}, nil, access.ErrConflict
	}
	return v.Meta, func(call context.Context, dst io.Writer) error {
		// Re-admit the exact record for every actual read, including the
		// second pass which transfers a verified image build context.
		if err := s.Bus.DB.Write(call, func(ctx context.Context, tx *sql.Tx) error {
			if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
				return err
			}
			live, err := s.readOriginal(ctx, tx, a.Space, ref)
			if err != nil || !reflect.DeepEqual(live.Meta, v.Meta) || !bytes.Equal(live.Ref, v.Ref) {
				return access.ErrConflict
			}
			return nil
		}); err != nil {
			return err
		}
		return v.check(call, s, a.Space, dst)
	}, nil
}

// ResolveComposeEnvironment gets exactly the variable layer of the service
// machine. The caller selects declared names in memory. No values are
// returned by a route or stored as plaintext in the graph or its receipts.
func (s *Service) ResolveComposeEnvironment(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ContainerTarget, g api.GraphRef, ports []api.GraphPort, sources []api.GraphEnvironmentSource) (map[string]string, string, error) {
	if g.ID == "" || s.Graph == nil {
		return nil, "", access.ErrDenied
	}
	if err := s.Graph.CheckProjectScope(ctx, tx, a.Space, g.ID, ref.ProjectID); err != nil {
		return nil, "", err
	}
	dst, _, err := s.VerifiedTarget(ctx, tx, a, ref.ProjectID, ref.TargetID, ref.Revision, g)
	if err != nil {
		return nil, "", err
	}
	env, err := s.environment(ctx, tx, a, dst.Machine, graphVariables(ports, sources)...)
	if err != nil {
		return nil, "", err
	}
	return env.values, env.stamp.Revisions, nil
}
