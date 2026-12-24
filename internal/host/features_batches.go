//go:build iot || rooms || complete

package host

import (
	"context"
	"database/sql"

	actions "github.com/Yui100901/matrestra/internal/modules/actions/app"
	"github.com/Yui100901/matrestra/internal/modules/actions/contract"
	batches "github.com/Yui100901/matrestra/internal/modules/batches/app"
	batcheshttp "github.com/Yui100901/matrestra/internal/modules/batches/http"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func batchService(rt access.Runtime, s *actions.Service) *batches.Service {
	return &batches.Service{Runtime: rt, Actions: s, Resolve: nodes.Resolve, Groups: &nodes.Service{Runtime: rt}}
}

func wireActionParents(rt access.Runtime, s *actions.Service) {
	batch := batchService(rt, s)
	scenes := sceneService(rt, startup{})
	s.CheckOrigin = func(ctx context.Context, tx *sql.Tx, d contract.Dispatch) error {
		if d.Origin.Source == "scene" {
			return scenes.CheckAction(ctx, tx, d)
		}
		return batch.Check(ctx, tx, d)
	}
	s.CheckReservation = scenes.CheckReservation
}
func mountBatches(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	acts, err := actionService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	s := batchService(rt, acts)
	s.Register(init.worker)
	batcheshttp.Mount(r, s)
	return nil
}
