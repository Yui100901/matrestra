//go:build logs || services

package host

import (
	"context"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
)

func attachCollectors(context.Context, *services.Service, startup) error { return nil }
