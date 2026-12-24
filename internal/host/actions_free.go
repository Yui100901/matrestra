//go:build iot || rooms || mqtt || wss || sensors

package host

import (
	"context"
	actions "github.com/Yui100901/matrestra/internal/modules/actions/app"
)

func attachActionLicense(context.Context, *actions.Service, []byte) error { return nil }
