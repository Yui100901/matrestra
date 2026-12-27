//go:build complete

package host

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/Yui100901/matrestra/api"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	stream "github.com/Yui100901/matrestra/internal/modules/logs/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	scope "github.com/Yui100901/matrestra/internal/modules/nodes/contract"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func signalDevice(ctx context.Context, tx *sql.Tx, space, id string) (api.NodeDetail, int64, error) {
	n, err := nodes.Resolve(ctx, tx, space, id)
	if err != nil {
		return api.NodeDetail{}, 0, err
	}
	d, err := identity.ByNode(ctx, tx, space, id)
	if err != nil {
		return api.NodeDetail{}, 0, err
	}
	if n.Retired || d.State != "active" || d.TypeID != n.TypeID || d.Capability != n.Version {
		return api.NodeDetail{}, 0, access.ErrDenied
	}
	return n, d.Generation, nil
}

func deviceLogTarget(ctx context.Context, tx *sql.Tx, space string, src api.LogSource) (api.Node, error) {
	n, _, err := signalDevice(ctx, tx, space, src.Target)
	if err != nil {
		return api.Node{}, err
	}
	if !telemetry.LogField(n, src.Selector) {
		return api.Node{}, access.ErrDenied
	}
	return n.Node, nil
}

// The ordinary viewer and the graph consume the same registered, versioned
// source. No running console, external file reader or SSH session is needed.
func deviceLogs(rt access.Runtime) logs.Adapter {
	return logs.Adapter{Module: "telemetry",
		Resources: func(ctx context.Context, tx *sql.Tx, space string, v api.LogSource) ([]access.ObjectCheck, error) {
			n, err := deviceLogTarget(ctx, tx, space, v)
			return []access.ObjectCheck{{Point: "telemetry.events", Target: scope.Scope(n)}}, err
		},
		Freeze: func(ctx context.Context, tx *sql.Tx, a access.Subject, v api.LogSource) (string, error) {
			n, err := deviceLogTarget(ctx, tx, a.Space, v)
			if err != nil {
				return "", err
			}
			if err = rt.Background(ctx, tx, a, "telemetry.events", scope.Scope(n)); err != nil {
				return "", err
			}
			return fmt.Sprintf("device.%s.%d.%d", n.ID, n.Revision, n.Version), nil
		},
		Read: func(ctx context.Context, c logs.Collection, cur stream.Cursor, guard func(context.Context, *sql.Tx) error) (stream.Batch, error) {
			var b stream.Batch
			err := rt.Bus.DB.Write(ctx, func(ctx context.Context, tx *sql.Tx) error {
				if err := guard(ctx, tx); err != nil {
					return err
				}
				n, err := deviceLogTarget(ctx, tx, c.Actor.Space, c.Source)
				if err != nil {
					return err
				}
				b, err = telemetry.DeviceLogs(ctx, tx, c.Actor.Space, n, c.Source.Selector, cur)
				return err
			})
			return b, err
		},
	}
}
