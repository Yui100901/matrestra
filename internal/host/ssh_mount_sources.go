//go:build delivery || containers || complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	remote "github.com/Yui100901/matrestra/internal/modules/ssh/app"
	"github.com/Yui100901/matrestra/internal/modules/ssh/contract"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// SSH mounts before delivery and Docker. Resolve the optional owners only
// at request time so reduced assemblies never import an absent engine.
func (p *featurePorts) bindMountSources(s *remote.Service) {
	s.MountProjects = func(ctx context.Context, tx *sql.Tx, a access.Subject, b api.SSHBinding) (contract.MountSources, error) {
		if p == nil || p.delivery == nil {
			return contract.MountSources{}, nil
		}
		return p.delivery.MountSources(ctx, tx, a, b)
	}
	s.MountEngine = func() remote.MountEngine {
		if p == nil || p.delivery == nil {
			return nil
		}
		v, _ := p.delivery.Versions.(remote.MountEngine)
		return v
	}
}
