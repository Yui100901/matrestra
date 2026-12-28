package app

import (
	"context"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// IncidentCatalog is optional and server-scoped, even when the server has
// a project association. Engine access is audited and rechecked on return.
func (s *Service) IncidentCatalog(ctx context.Context, ref api.ContainerTarget) (api.SSHIncidentDocker, error) {
	var out api.SSHIncidentDocker
	if ref.ProjectID != "" || !strings.HasPrefix(ref.TargetID, serverPrefix) {
		return out, access.ErrDenied
	}
	err := s.observe(ctx, ref, "containers.read", false, func(b binding, p Policy, guard Guard) error {
		return s.Connect(ctx, b.Actor, b.Machine, p, guard, func(c Engine) error {
			r, ok := c.(interface {
				IncidentCatalog(context.Context) (api.SSHIncidentDocker, error)
			})
			if !ok {
				return access.ErrConflict
			}
			var err error
			out, err = r.IncidentCatalog(ctx)
			return err
		})
	})
	if err != nil {
		return api.SSHIncidentDocker{}, err
	}
	return out, nil
}
