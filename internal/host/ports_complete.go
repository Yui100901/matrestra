//go:build complete

package host

import (
	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	graphs "github.com/Yui100901/matrestra/internal/modules/engine/app"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	logs "github.com/Yui100901/matrestra/internal/modules/logs/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
	services "github.com/Yui100901/matrestra/internal/modules/services/app"
)

type featurePorts struct {
	events   *events.Service
	services *services.Service
	delivery *delivery.Service
	scenes   *scenes.Service
	engine   *graphs.Service
	logs     *logs.Service
}
