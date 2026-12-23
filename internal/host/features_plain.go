//go:build resources

package host

import (
	"context"

	devices "github.com/Yui100901/matrestra/internal/modules/identity/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

// No product or commercial provider is linked in the ordinary node package.
func deviceOperations(context.Context, access.Runtime, []byte, *devices.Service) (devices.Effect, error) {
	return nil, nil
}
