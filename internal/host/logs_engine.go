//go:build complete

package host

import (
	"context"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
)

func attachLogs(ctx context.Context, s *logs.Service, init startup) error {
	init.ports.logs = s
	s.Providers["device"] = deviceLogs(s.Runtime)
	if err := init.ports.engine.Install(logProvider(s), qualityProvider(s.Runtime)); err != nil {
		return err
	}
	s.Providers["task"] = logs.Stored(s.Runtime, "engine", engine.LogResource, engine.Output)
	return attachOpsLogs(ctx, s, init)
}
