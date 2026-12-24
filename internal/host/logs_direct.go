//go:build logs

package host

import (
	"context"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
)

func attachLogs(context.Context, *logs.Service, startup) error { return nil }
