//go:build ops || logs || complete

package host

import (
	"context"

	"github.com/go-chi/chi/v5"

	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	logshttp "github.com/Yui100901/matrestra/internal/modules/logs/http"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountLogs(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := &logs.Service{Runtime: rt, Providers: map[string]logs.Adapter{"service": logs.Stored(rt, "services", services.LogResource, services.Output)}}
	if err := attachLogs(ctx, s, init); err != nil {
		return err
	}
	go s.RunCleanup(ctx)
	logshttp.Mount(r, s)
	return nil
}
