//go:build iot || rooms || complete

package host

import (
	"context"
	events "github.com/Yui100901/matrestra/internal/modules/events/app"
	nodes "github.com/Yui100901/matrestra/internal/modules/nodes/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
)

func sceneActions(ctx context.Context, s *scenes.Service, init startup) error {
	a, err := actionService(ctx, s.Runtime, init.master)
	if err != nil {
		return err
	}
	s.Actions = a
	init.ports.scenes = s
	return nil
}
func sceneNodes(s *scenes.Service) {
	s.EventCursor = events.Cursor
	s.Node = nodes.Resolve
	s.Type = nodes.TypeVersion
}
