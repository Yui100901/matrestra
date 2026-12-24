//go:build iot || rooms || mqtt || wss || sensors || resources

package host

import (
	"context"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func deviceInvalidation(access.Runtime, *devices.Providers) {}

// No product or commercial provider is linked in the ordinary node package.
func commercialOperations(context.Context, access.Runtime, []byte, *devices.Service) (devices.Effect, error) {
	return nil, nil
}

func restrictedFeatures(context.Context, access.Runtime, []byte) (deviceGrant, error) {
	return nil, nil
}
