//go:build complete

package host

import (
	"context"
	engine "github.com/Yui100901/matrestra/internal/modules/engine/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
)

func attachLogs(ctx context.Context, s *logs.Service, init startup) error {
	s.Providers["task"] = logs.Stored(s.Runtime, "engine", engine.LogResource, engine.Output)
	return attachHostLogs(ctx, s, init)
}
