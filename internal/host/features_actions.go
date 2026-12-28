//go:build iot || rooms || mqtt || wss || sensors || complete

package host

import (
	"context"
	"database/sql"
	"errors"
	"os"

	"github.com/Yui100901/matrestra/api"
	actions "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/modules/actions/gateway"
	actionshttp "github.com/Yui100901/matrestra/internal/modules/actions/http"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	schema "github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/internal/platform/work"
	"github.com/go-chi/chi/v5"
)

func actionService(ctx context.Context, rt access.Runtime, master []byte) (*actions.Service, error) {
	g, err := gateway.New(os.Getenv("MATRESTRA_GATEWAYS"), os.Getenv("MATRESTRA_GATEWAY_CA"), os.Getenv("MATRESTRA_GATEWAY_CERT"), os.Getenv("MATRESTRA_GATEWAY_KEY"))
	if err != nil {
		return nil, err
	}
	s := &actions.Service{Runtime: rt, Inventory: nodes.Inventory, Resolve: nodes.Resolve, Identity: identities.ByNode, Values: schema.Values, Gateway: g}
	key, err := rt.Bus.DB.Subkey(ctx, master, actions.GatewayKeyPurpose)
	if err != nil {
		return nil, err
	}
	if err = s.BindGatewayKey(key); err != nil {
		return nil, err
	}
	s.Reading = func(ctx context.Context, tx *sql.Tx, space, node, key string) (*api.Reading, error) {
		if err := rt.Bus.Require(ctx, tx, "telemetry"); err != nil {
			if errors.Is(err, work.ErrUnavailable) {
				return nil, nil
			}
			return nil, err
		}
		n, err := nodes.Resolve(ctx, tx, space, node)
		if errors.Is(err, access.ErrDenied) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		return telemetry.Latest(ctx, tx, space, n.Node, "property", key, rt.Bus.Now().UnixMilli())
	}
	if err := attachActionLicense(ctx, s, master); err != nil {
		return nil, err
	}
	wireActionParents(rt, s)
	return s, nil
}

func mountActions(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s, err := actionService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	if init.checks != nil {
		// Hold only the loaded adapter. Refresh validity using the local
		// clock, without re-reading a key or opening a connection.
		init.checks["actions"] = func() []api.ModuleCheck {
			count, valid := gateway.Readiness(s.Gateway, rt.Bus.Now())
			return []api.ModuleCheck{configured("gateways", count), {Code: "gateway_mtls", Ready: valid}}
		}
	}
	if init.spaceChecks != nil {
		init.spaceChecks["actions"] = func(ctx context.Context, tx *sql.Tx, space string) ([]api.ModuleCheck, error) {
			count, valid, err := s.GatewayReadiness(ctx, tx, space)
			if err != nil {
				return nil, err
			}
			return []api.ModuleCheck{configured("gateways", count), {Code: "gateway_mtls", Ready: valid}}, nil
		}
	}
	s.Register(init.worker)
	actionshttp.Mount(r, s)
	return nil
}
