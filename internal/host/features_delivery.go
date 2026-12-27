//go:build delivery || containers || complete

package host

import (
	"context"
	"github.com/go-chi/chi/v5"
	"os"

	delivery "github.com/Yui100901/matrestra/internal/modules/delivery/app"
	"github.com/Yui100901/matrestra/internal/modules/delivery/gitstore"
	deliveryhttp "github.com/Yui100901/matrestra/internal/modules/delivery/http"
	projects "github.com/Yui100901/matrestra/internal/modules/projects/app"
	"github.com/Yui100901/matrestra/internal/platform/access"
)

func mountDelivery(ctx context.Context, r chi.Router, rt access.Runtime, init startup) error {
	sources, err := gitstore.Parse(os.Getenv("MATRESTRA_GIT_SOURCES"))
	if err != nil {
		return err
	}
	vault, err := vaultService(ctx, rt, init.master)
	if err != nil {
		return err
	}
	s := &delivery.Service{Runtime: rt, Vault: vault, Origins: sources, Project: projects.Workspace, Graph: init.ports.engine}
	if err := s.RecoverStreams(ctx); err != nil {
		return err
	}
	if err := attachDelivery(ctx, s, init); err != nil {
		return err
	}
	init.checks.snapshot("delivery", configured("git_sources", len(s.Origins)), configured("build_hosts", len(s.Machines.Builders)), configured("deploy_hosts", len(s.Machines.Hosts)))
	init.ports.delivery = s
	s.Register(init.worker)
	init.search.Register("delivery", s.FindRepositories, "repository")
	init.search.Register("delivery", s.FindBuilds, "build")
	init.search.Register("delivery", s.FindArtifacts, "artifact")
	deliveryhttp.Mount(r, s)
	deliveryhttp.Hooks(init.public, s)
	return nil
}
