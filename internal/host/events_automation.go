//go:build rooms || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/engine/contract"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
)

func attachEventRules(s *events.Service, init startup) {
	s.Automate = func(ctx context.Context, tx *sql.Tx, space string, n api.Node, e api.DeviceEvent) error {
		if init.ports.scenes != nil {
			if err := init.ports.scenes.Dispatch(ctx, tx, space, n, e); err != nil {
				return err
			}
		}
		eng := init.ports.engine
		if eng == nil {
			return nil
		}
		for _, id := range []string{"projects", "engine"} {
			if err := s.Bus.Require(ctx, tx, id); err != nil {
				if errors.Is(err, work.ErrUnavailable) {
					return nil
				}
				return err
			}
		}
		v := contract.Sample{Signal: contract.Signal{Space: space, ID: e.ID, Issuer: "events", At: e.At}, Event: e.Kind, Quality: "good",
			Resource: api.ProjectUse{Target: n.ID, TargetRevision: n.Revision, Capability: n.Version, Field: e.Field}}
		return eng.DispatchResource(ctx, tx, v, func(a access.Subject) error { return s.RequireSubscription(ctx, tx, a, n, e.Field) })
	}
}
