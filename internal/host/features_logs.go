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
	key, err := rt.Bus.DB.Subkey(ctx, init.master, logs.HistoryKeyPurpose)
	if err != nil {
		return err
	}
	defer clear(key)
	if err = s.EnableHistory(key); err != nil {
		return err
	}
	if init.spaceHooks != nil {
		init.spaceHooks(s.SpaceHooks())
	}
	if err := attachLogs(ctx, s, init); err != nil {
		return err
	}
	if link, ok := any(init.ports).(interface{ deploymentLogs(*logs.Service) }); ok {
		link.deploymentLogs(s)
	}
	go s.RunCleanup(ctx)
	go s.RunFollowers(ctx)
	logshttp.Mount(r, s)
	return nil
}
