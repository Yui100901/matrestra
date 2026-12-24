//go:build complete

package host

import (
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

type featurePorts struct {
	delivery *delivery.Service
	scenes   *scenes.Service
	engine   *graphs.Service
	logs     *logs.Service
}
