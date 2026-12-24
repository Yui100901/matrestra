// Package containersteps adapts the opt-in handlers to the graph protocol.
// The file delivery service and the graph engine do not import this package.
package containersteps

import (
	"context"
	"database/sql"
	"strings"

	"github.com/Yui100901/matrestra/api"
	"github.com/Yui100901/matrestra/internal/modules/containers/app"
	"github.com/Yui100901/matrestra/internal/modules/containers/domain"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	effects "github.com/Yui100901/matrestra/internal/modules/engine/domain"
)

func Install(g *graphs.Service, s *app.Service) error {
	var providers []graphs.Provider
	for _, v := range domain.Steps() {
		providers = append(providers, graphs.Provider{Spec: v, Handler: handler{s, strings.TrimPrefix(v.Type, "containers.")}})
	}
	return g.Install(providers...)
}

type handler struct {
	service *app.Service
	kind    string
}

func (h handler) Authorize(ctx context.Context, tx *sql.Tx, op graphs.Operation) error {
	return h.service.AuthorizeStep(ctx, tx, op.Task, h.kind)
}
func result(o api.ContainerOperation, err error) (effects.Result, error) {
	return effects.Result{Status: o.State, Outputs: domain.Outputs(o)}, err
}
func (h handler) Execute(ctx context.Context, op graphs.Operation) (effects.Result, error) {
	return result(h.service.RunStep(ctx, op.Task, h.kind))
}
func (h handler) Lookup(ctx context.Context, op graphs.Operation) (effects.Result, error) {
	return result(h.service.LookupStep(ctx, op.Task, h.kind))
}
