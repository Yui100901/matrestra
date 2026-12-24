//go:build (rooms || flows) && !complete

package host

import (
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

type featurePorts struct {
	engine *graphs.Service
	scenes *scenes.Service
}
