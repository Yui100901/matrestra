//go:build complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/contract"
	sshapp "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// SSH may mount before log providers. Resolve the optional adapter on use.
func (p *featurePorts) bindUnitLocation(s *sshapp.Service) {
	s.CheckLocation = func(ctx context.Context, tx *sql.Tx, a access.Subject, ref api.RuntimeLocation, kind, target string) error {
		if p.logs == nil {
			return access.ErrDenied
		}
		return p.logs.CheckLocation(ctx, tx, a, ref, kind, target)
	}
}

// Pin a managed source to the exact deployment location. A subsequent edit
// cannot silently move a reviewed collector to a different server.
func (*featurePorts) deploymentLogs(s *logs.Service) {
	s.ServiceName = func(ctx context.Context, tx *sql.Tx, space, id string) (string, error) {
		ref, err := delivery.TargetScope(ctx, tx, space, id)
		return ref.Service, err
	}
	s.Deployment = func(ctx context.Context, tx *sql.Tx, space string, v api.LogSource, summary bool) ([]access.ObjectCheck, error) {
		if s.Bus.Require(ctx, tx, "delivery") != nil {
			return nil, access.ErrDenied
		}
		ref, err := delivery.TargetScope(ctx, tx, space, v.DeploymentID)
		if err != nil || ref.ProjectID != v.ProjectID || (!summary && ref.Revision != v.DeploymentRevision) ||
			v.Kind == "container" && ref.ID != v.Target || v.Kind == "journal" && ref.Machine.Target != v.Target {
			return nil, access.ErrDenied
		}
		scope := projects.Scope(v.ProjectID)
		return []access.ObjectCheck{{Point: "projects.read", Target: scope}, {Point: "delivery.read", Target: scope}, {Point: "delivery.artifacts", Target: scope}}, nil
	}
}
