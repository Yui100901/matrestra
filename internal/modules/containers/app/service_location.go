package app

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) checkLocation(ctx context.Context, tx *sql.Tx, o operation) error {
	ref := o.Location
	if ref == nil {
		return nil
	}
	if s.CheckLocation == nil || !control(o.Kind) || o.ProjectID == "" || o.ProjectID != ref.ProjectID ||
		o.Host.TargetID != ref.DeploymentID || o.Host.Revision != ref.DeploymentRevision || o.Name != ref.Name {
		return access.ErrDenied
	}
	return s.CheckLocation(ctx, tx, o.Binding.Actor, *ref, "container", o.Host.TargetID)
}
