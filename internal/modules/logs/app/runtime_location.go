package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/logs/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// CheckLocation re-resolves a service card's binding in the caller's own
// transaction, including at the last dispatch fence. Never substitute the
// collector for the operator. The host owner also checks its control grant.
func (s *Service) CheckLocation(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.RuntimeLocation, kind, target string) error {
	if ref.SourceID == "" || ref.SourceRevision <= 0 || ref.ProjectID == "" || ref.DeploymentID == "" || ref.DeploymentRevision <= 0 || ref.Name == "" || target == "" {
		return access.ErrInvalid
	}
	selector := ref.Name
	switch kind {
	case "container":
		if target != ref.DeploymentID {
			return access.ErrInvalid
		}
		selector = "name:" + ref.Name
	case "journal":
	default:
		return access.ErrInvalid
	}
	c, err := get(ctx, tx, a.Space, ref.SourceID)
	if err != nil {
		return err
	}
	v := c.Source
	if !v.Enabled || v.Kind != kind || v.Target != target || v.Selector != selector || v.ProjectID != ref.ProjectID ||
		v.DeploymentID != ref.DeploymentID || v.DeploymentRevision != ref.DeploymentRevision || v.Revision != ref.SourceRevision {
		return access.ErrDenied
	}
	if err = s.Background(ctx, tx, a, "logs.read", contract.Scope(v)); err != nil {
		return err
	}
	provider, err := s.provider(ctx, tx, kind)
	if err != nil {
		return err
	}
	checks, err := provider.checks(ctx, tx, a.Space, v)
	if err != nil {
		return err
	}
	for _, check := range checks {
		if err = s.Background(ctx, tx, a, check.Point, check.Target); err != nil {
			return err
		}
	}
	return s.collectible(ctx, tx, c)
}
