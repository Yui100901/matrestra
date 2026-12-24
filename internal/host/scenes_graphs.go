//go:build flows || rooms || complete

package host

import scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"

func sceneGraphs(s *scenes.Service, init startup) {
	if init.ports != nil && init.ports.engine != nil {
		s.Graphs = init.ports.engine
	}
}
