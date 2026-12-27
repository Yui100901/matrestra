package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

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

// VerifiedExecutable returns an immutable, verified single-file original
// to an authorized in-process consumer. No workspace path or script escapes.
func (s *Service) VerifiedExecutable(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.ArtifactRef) (api.Artifact, []byte, error) {
	if _, err := s.authorize(ctx, tx, a, ref.ProjectID, "delivery.artifacts"); err != nil {
		return api.Artifact{}, nil, err
	}
	v, err := s.readOriginal(ctx, tx, a.Space, ref)
	if err != nil || v.Meta.Product.Kind != "file" || !v.Meta.Executable || len(v.Content.Files) != 1 {
		return api.Artifact{}, nil, access.ErrConflict
	}
	return v.Meta, v.Content.Files[0].Data, nil
}
