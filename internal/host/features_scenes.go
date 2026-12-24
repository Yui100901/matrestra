//go:build iot || rooms || flows || complete

package host

import (
	"context"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	scenes "github.com/Yui100901/matrestra/internal/modules/scenes/app"
	sceneshttp "github.com/Yui100901/matrestra/internal/modules/scenes/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
	"github.com/go-chi/chi/v5"
)

func attachProjectScenes(s *projects.Service) { s.Scenes = scenes.References }

func sceneService(rt access.Runtime, init startup) *scenes.Service {
	s := &scenes.Service{Runtime: rt, Workspace: projects.Workspace, Environment: projects.Environment, Use: projectService(rt).RequireUse}
	sceneNodes(s)
	sceneGraphs(s, init)
	return s
}
func mountScenes(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	sceneshttp.Mount(r, sceneService(rt, init))
	return nil
}
