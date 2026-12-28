//go:build iot || rooms || flows || delivery || containers || projects || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"

	catalog "github.com/Yui100901/matrestra/internal/modules/catalog/app"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	projectshttp "github.com/Yui100901/matrestra/internal/modules/projects/http"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func projectService(rt access.Runtime) *projects.Service {
	s := &projects.Service{Runtime: rt, Providers: projects.Providers{
		Link: catalog.Link, Unlink: catalog.Unlink, Summaries: catalog.Summaries, Facts: projectFacts,
	}}
	attachProjectScenes(s)
	attachSettingUsers(s)
	return s
}
func mountProjects(_ context.Context, r chi.Router, rt access.Runtime, init startup) error {
	s := projectService(rt)
	attachProjectServers(s)
	attachProjectCards(s, init.ports)
	init.related["projects"] = s.RelatedProjects
	init.search.RegisterNames("projects", s.ProjectNames)
	init.search.Register("projects", s.FindProjects, "project", "environment")
	projectshttp.Mount(r, s)
	return nil
}
