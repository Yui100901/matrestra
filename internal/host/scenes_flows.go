//go:build flows

package host

import (
	"context"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

func sceneActions(context.Context, *scenes.Service, startup) error { return nil }

func sceneNodes(_ *scenes.Service) {}
