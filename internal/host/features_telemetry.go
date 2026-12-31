//go:build iot || rooms || mqtt || wss || sensors || complete

package host

import (
	"context"
	"database/sql"
	"encoding/json"

	"github.com/Yui100901/matrestra/api"
	identities "github.com/Yui100901/matrestra/internal/modules/identity/app"
	identity "github.com/Yui100901/matrestra/internal/modules/identity/contract"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	schema "github.com/Yui100901/matrestra/internal/modules/nodes/domain"
	telemetry "github.com/Yui100901/matrestra/internal/modules/telemetry/app"
	facts "github.com/Yui100901/matrestra/internal/modules/telemetry/contract"
	telemetryhttp "github.com/Yui100901/matrestra/internal/modules/telemetry/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/Yui100901/matrestra/protocol/device"
	"github.com/go-chi/chi/v5"
)

func telemetryService(rt access.Runtime) *telemetry.Service {
	return &telemetry.Service{Runtime: rt, Inventory: nodes.Inventory, Resolve: nodes.Resolve, Generation: identities.Generation, Forward: eventService(rt).Observe,
		Policy: func(s api.NodeSchema, kind, key string, v json.RawMessage) (int64, bool, bool) {
			p, ok := schema.Report(s, kind, key, v)
			return p.FreshSeconds, p.Licensed, ok
		}}
}
func mountTelemetry(_ context.Context, r chi.Router, rt access.Runtime, _ startup) error {
	telemetryhttp.Mount(r, telemetryService(rt))
	return nil
}
func deviceOperations(ctx context.Context, rt access.Runtime, master []byte, ids *identities.Service) (identities.Effect, error) {
	commerce, err := commercialOperations(ctx, rt, master, ids)
	if err != nil {
		return nil, err
	}
	actions, err := actionService(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	var diagnostic identities.Effect
	if ports, ok := any(&featurePorts{}).(interface {
		diagnosticEffect(context.Context, access.Runtime, []byte) (identities.Effect, error)
	}); ok {
		diagnostic, err = ports.diagnosticEffect(ctx, rt, master)
		if err != nil {
			return nil, err
		}
	}
	s := telemetryService(rt)
	next := s.Forward
	s.Forward = func(ctx context.Context, tx *sql.Tx, f facts.Fact) error {
		if err := actions.Observe(ctx, tx, f.Space, f.Node, f.Reading); err != nil {
			return err
		}
		return next(ctx, tx, f)
	}
	s.Grant, err = restrictedFeatures(ctx, rt, master)
	if err != nil {
		return nil, err
	}
	return func(ctx context.Context, tx *sql.Tx, d identity.Subject, q device.Request) (json.RawMessage, device.Code, error) {
		switch q.Operation {
		case "diagnostic":
			if diagnostic == nil {
				return nil, device.Unsupported, nil
			}
			return diagnostic(ctx, tx, d, q)
		case "action":
			return actions.Effect(ctx, tx, d, q)
		case "property", "event":
			return s.Effect(ctx, tx, d, q)
		default:
			if commerce != nil {
				return commerce(ctx, tx, d, q)
			}
			return nil, device.Unsupported, nil
		}
	}, nil
}
