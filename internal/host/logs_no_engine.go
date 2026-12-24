//go:build ops

package host

import (
	"context"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
)

func attachLogs(ctx context.Context, s *logs.Service, init startup) error {
	return attachOpsLogs(ctx, s, init)
}
