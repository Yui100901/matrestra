//go:build resources || license

package host

import (
	"context"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func deviceOperations(ctx context.Context, rt access.Runtime, master []byte, identities *devices.Service) (devices.Effect, error) {
	return commercialOperations(ctx, rt, master, identities)
}

func attachOverview(access.Runtime, *devices.OverviewSources) {}
