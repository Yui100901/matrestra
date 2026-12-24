//go:build iot && !complete

package host

import (
	"context"
	"database/sql"

	"github.com/Yui100901/matrestra/api"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

type featurePorts struct{ scenes *scenes.Service }

func attachEventRules(s *events.Service, init startup) {
	s.Automate = func(ctx context.Context, tx *sql.Tx, space string, n api.Node, e api.DeviceEvent) error {
		if init.ports.scenes == nil {
			return nil
		}
		return init.ports.scenes.Dispatch(ctx, tx, space, n, e)
	}
}
