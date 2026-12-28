package app

import (
	"context"
	"time"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func (s *Service) ContainerLogCheck(ctx context.Context, in api.ContainerLogQuery) (api.ContainerLogCheck, error) {
	if s.CheckLogSource == nil {
		return api.ContainerLogCheck{}, access.ErrDenied
	}
	if !domain.ContainerID.MatchString(in.ContainerID) || !object.MatchString(in.Source.ID) || in.Source.Revision < 1 {
		return api.ContainerLogCheck{}, access.ErrInvalid
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	var out api.ContainerLogCheck
	// Both the selected Docker binding and the log source are checked again
	// before delivering the result. The logs module owns collector credentials.
	err := s.observe(ctx, in.Target, "containers.read", false, func(b binding, _ Policy, _ Guard) error {
		if b.Host.ContainerTarget != in.Target {
			return access.ErrDenied
		}
		var err error
		out, err = s.CheckLogSource(ctx, in)
		return err
	})
	if err != nil {
		return api.ContainerLogCheck{}, err
	}
	return out, nil
}
