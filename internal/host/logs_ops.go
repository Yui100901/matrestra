//go:build ops || complete

package host

import (
	"context"

	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	ops "github.com/Yui100901/matrestra/internal/modules/ops/app"
)

func attachOpsLogs(ctx context.Context, s *logs.Service, init startup) error {
	s.Providers["operation"] = logs.Stored(s.Runtime, "ops", ops.LogResource, ops.Output)
	return attachHostLogs(ctx, s, init)
}
