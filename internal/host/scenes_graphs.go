//go:build flows || rooms || complete

package host

import (
	engine "github.com/Yui100901/matrestra/internal/modules/engine/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

func sceneGraphs(s *scenes.Service, init startup) {
	if init.ports != nil && init.ports.engine != nil {
		s.Graphs = init.ports.engine
		init.ports.engine.CheckPinned = s.CheckPinned
		return
	}
	// A device transport can be created independently of the management
	// router. Its guard only needs the engine's pure built-in registry.
	if graphs, err := engine.New(s.Runtime); err == nil {
		graphs.CheckPinned = s.CheckPinned
		s.Graphs = graphs
	}
}
