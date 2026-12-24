//go:build iot || rooms || complete

package host

import (
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

func sceneNodes(s *scenes.Service) { s.Node = nodes.Resolve; s.Type = nodes.TypeVersion }
